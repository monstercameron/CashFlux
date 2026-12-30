// SPDX-License-Identifier: MIT

package apphost

import (
	"context"
	"errors"
	"fmt"
	"io"
	"math/rand/v2"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/appstate"
	"github.com/monstercameron/CashFlux/internal/budgeting"
	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/customfields"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/accounts"
	"github.com/monstercameron/CashFlux/internal/kernel/allocation"
	"github.com/monstercameron/CashFlux/internal/kernel/assistant"
	"github.com/monstercameron/CashFlux/internal/kernel/budgets"
	"github.com/monstercameron/CashFlux/internal/kernel/categories"
	"github.com/monstercameron/CashFlux/internal/kernel/credit"
	"github.com/monstercameron/CashFlux/internal/kernel/dashboard"
	"github.com/monstercameron/CashFlux/internal/kernel/goals"
	"github.com/monstercameron/CashFlux/internal/kernel/loans"
	kreports "github.com/monstercameron/CashFlux/internal/kernel/reports"
	"github.com/monstercameron/CashFlux/internal/kernel/rules"
	"github.com/monstercameron/CashFlux/internal/kernel/transactions"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/repay"
	"github.com/monstercameron/CashFlux/internal/reportview"
	"github.com/monstercameron/CashFlux/internal/store"
	"github.com/monstercameron/CashFlux/internal/widgetcfg"
)

// assertUndoRedoAndReload verifies that Undo restores non-history tables byte-for-byte,
// Redo (Undo of the undo receipt) restores the post-command tables byte-for-byte, and
// a fresh cold reload from ExportJSON matches the live state.
func assertUndoRedoAndReload(t *testing.T, ctx context.Context, app *appstate.App, host *Host, label string, before map[string][]byte, rec kernel.Receipt) {
	t.Helper()
	after := dumpNonHistoryTables(t, ctx, app)
	undoRec, err := host.Kernel.Undo(ctx, rec)
	if err != nil {
		t.Fatalf("%s Undo: %v", label, err)
	}
	assertTablesEqual(t, label+" after Undo", before, dumpNonHistoryTables(t, ctx, app))

	if _, err := host.Kernel.Undo(ctx, undoRec); err != nil {
		t.Fatalf("%s Redo: %v", label, err)
	}
	assertTablesEqual(t, label+" after Redo", after, dumpNonHistoryTables(t, ctx, app))

	coldApp, _ := cloneColdHost(t, app, func() time.Time { return host.Kernel.Now() }, "")
	assertTablesEqual(t, label+" after reload", after, dumpNonHistoryTables(t, ctx, coldApp))
}

// independentMonthlyInterest computes exact half-away-from-zero monthly interest
// round(|owed| * apr / 1200) using big.Rat with no floating-point rounding drift.
func independentMonthlyInterest(owedMinor int64, apr float64) int64 {
	if owedMinor <= 0 || apr <= 0 {
		return 0
	}
	r, err := money.RateOf(apr)
	if err != nil {
		panic(err)
	}
	monthly, err := r.Div(mustRate(1200, 1))
	if err != nil {
		panic(err)
	}
	got, err := monthly.Of(owedMinor, money.RoundHalfAwayFromZero)
	if err != nil {
		panic(err)
	}
	return got
}

func mustRate(n, d int64) money.Rate {
	r, err := money.NewRate(n, d)
	if err != nil {
		panic(err)
	}
	return r
}

// TestLoansRateStartAndPreviewEditRandom checks dated rate changes starting on unrated or rated
// loans (0/2/3-decimal currencies, both liability signs, leap days, older records) and verifies
// Accounts.PreviewEdit == Accounts.Edit (including balance confirmation, past balance day,
// repeated balance, Undo, Redo, and JSON reload).
func TestLoansRateStartAndPreviewEditRandom(t *testing.T) {
	t.Parallel()
	rng := rand.New(rand.NewPCG(20261227, 8101))
	ctx := t.Context()
	currencies := []string{"USD", "JPY", "KWD"}
	scales := map[string]int64{"USD": 100, "JPY": 1, "KWD": 1000}

	for trial := range 30 {
		cur := currencies[rng.IntN(len(currencies))]
		scale := scales[cur]
		year := []int{2024, 2026}[rng.IntN(2)]
		sign := []domain.LiabilitySign{domain.LiabilityNegativeOwed, domain.LiabilityPositiveOwed}[rng.IntN(2)]
		today := time.Date(year, time.June, 20, 12, 0, 0, 0, time.UTC)

		app, host := emptyHost(t)
		app.SetClock(func() time.Time { return today })
		s := app.Settings()
		s.BaseCurrency = cur
		if err := app.PutSettings(s); err != nil {
			t.Fatal(err)
		}

		principal := (rng.Int64N(150) + 50) * 100 * scale // 5,000..20,000 whole units
		payAmt := (rng.Int64N(30) + 20) * 10 * scale      // 200..500 whole units
		opening := -principal
		if sign == domain.LiabilityPositiveOwed {
			opening = principal
		}

		if err := app.PutAccount(domain.Account{
			ID: "chk", Name: "Checking", Class: domain.ClassAsset, Type: domain.TypeChecking,
			Currency: cur, OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared,
			OpeningBalance: money.New(principal*10, cur),
		}); err != nil {
			t.Fatal(err)
		}

		// Start unrated on half the trials (testing d9c545873), rated on the other half.
		var initAPR *float64
		if rng.IntN(2) == 0 {
			v := float64(rng.IntN(120)+20) / 10.0 // 2.0..13.9%
			initAPR = &v
		}
		loanAcct := domain.Account{
			ID: "loan", Name: "Loan", Class: domain.ClassLiability, Type: domain.TypeLoan,
			Currency: cur, OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared,
			OpeningBalance:  money.New(opening, cur),
			LiabilitySign:   sign,
			MinPayment:      money.New(payAmt, cur),
			DueDayOfMonth:   10,
			OriginationDate: time.Date(year-1, time.January, 10, 0, 0, 0, 0, time.UTC),
			TermMonths:      60,
			InterestRateAPR: initAPR,
		}
		if err := app.PutAccount(loanAcct); err != nil {
			t.Fatal(err)
		}

		// Book payments across Feb (including leap day in 2024), Mar, Apr.
		febDay := 10
		if year == 2024 && rng.IntN(2) == 0 {
			febDay = 29
		}
		payDays := []time.Time{
			utcDay(year, time.February, febDay),
			utcDay(year, time.March, 10),
			utcDay(year, time.April, 10),
		}
		for i, pd := range payDays {
			if _, err := host.Accounts.Transfer(ctx, accounts.Transfer{
				ID: fmt.Sprintf("p-%d", i), FromAccountID: "chk", ToAccountID: "loan",
				Amount: money.New(payAmt, cur), Day: pd, Description: "Payment",
			}); err != nil {
				t.Fatalf("trial %d pay %d: %v", trial, i, err)
			}
		}

		// If unrated, verify zero interest booked; then set RateChanged starting June 1 and verify
		// an earlier May payment still books zero interest while a June payment matches exact formula.
		if initAPR == nil {
			for _, m := range []string{"02", "03", "04"} {
				if row, ok := app.TransactionByID(fmt.Sprintf("%sloan-%d-%s", repay.InterestPrefix, year, m)); ok {
					t.Fatalf("trial %d unrated loan booked interest %v in %s", trial, row.Amount, m)
				}
			}
			newRateBP := int64(rng.IntN(1000) + 150) // 1.50%..11.49%
			newRate := mustRate(newRateBP, 10000)
			june1 := utcDay(year, time.June, 1)

			beforeSet := dumpNonHistoryTables(t, ctx, app)
			f, err := host.Loans.Form(ctx, "loan")
			if err != nil {
				t.Fatal(err)
			}
			rec, err := host.Loans.SetTerms(ctx, loans.Edit{
				Stamp: f.Stamp,
				Terms: loans.Terms{
					AccountID: "loan", Rate: &newRate, RateKind: loans.RateChanged, RateFrom: june1,
					Payment: f.Terms.Payment,
				},
			})
			if err != nil {
				t.Fatalf("trial %d SetTerms(RateChanged on unrated): %v", trial, err)
			}
			assertUndoRedoAndReload(t, ctx, app, host, fmt.Sprintf("trial %d SetTerms", trial), beforeSet, rec)

			// May 10 (strictly before June 1) must book NO interest.
			if _, err := host.Accounts.Transfer(ctx, accounts.Transfer{
				ID: "p-may", FromAccountID: "chk", ToAccountID: "loan",
				Amount: money.New(payAmt, cur), Day: utcDay(year, time.May, 10), Description: "May pay",
			}); err != nil {
				t.Fatal(err)
			}
			if row, ok := app.TransactionByID(fmt.Sprintf("%sloan-%d-05", repay.InterestPrefix, year)); ok {
				t.Fatalf("trial %d May payment before RateFrom=June 1 booked %v interest", trial, row.Amount)
			}

			// June 10 (on/after June 1) must book exact monthly interest on remaining principal.
			// Remaining principal before June 10 = principal - 4*payAmt (since 0 prior interest).
			owedBeforeJune := principal - 4*payAmt
			wantJunInt := independentMonthlyInterest(owedBeforeJune, float64(newRateBP)/100.0)
			if _, err := host.Accounts.Transfer(ctx, accounts.Transfer{
				ID: "p-jun", FromAccountID: "chk", ToAccountID: "loan",
				Amount: money.New(payAmt, cur), Day: utcDay(year, time.June, 10), Description: "June pay",
			}); err != nil {
				t.Fatal(err)
			}
			junRow, ok := app.TransactionByID(fmt.Sprintf("%sloan-%d-06", repay.InterestPrefix, year))
			if !ok {
				t.Fatalf("trial %d June payment did not book interest", trial)
			}
			gotJunInt := junRow.Amount.Abs().Amount
			if gotJunInt != wantJunInt {
				t.Fatalf("trial %d (%s, %v) June interest = %d, want %d (owed=%d apr=%.2f%%)",
					trial, cur, sign, gotJunInt, wantJunInt, owedBeforeJune, float64(newRateBP)/100.0)
			}
			continue
		}

		// Rated loan: also add a future July 10 payment so balance confirmation on today still leaves
		// July open for restatement, and verify Accounts.PreviewEdit == Accounts.Edit.
		if rng.IntN(2) == 0 {
			if _, err := host.Accounts.Transfer(ctx, accounts.Transfer{
				ID: "p-jul", FromAccountID: "chk", ToAccountID: "loan",
				Amount: money.New(payAmt, cur), Day: utcDay(year, time.July, 10), Description: "July pay",
			}); err != nil {
				t.Fatal(err)
			}
		}

		form, err := host.Accounts.Form(ctx, "loan")
		if err != nil {
			t.Fatal(err)
		}
		nextAPR := float64(rng.IntN(140)+10) / 10.0
		if nextAPR == *initAPR {
			nextAPR += 1.5
		}
		rateKind := []accounts.RateKind{accounts.RateWasWrong, accounts.RateChanged}[rng.IntN(2)]
		var rateFrom time.Time
		if rateKind == accounts.RateChanged {
			rateFrom = []time.Time{utcDay(year, time.March, 1), utcDay(year, time.July, 1)}[rng.IntN(2)]
		}
		edit := accounts.Edit{
			Draft: form.Draft, Stamp: form.Stamp,
			RateKind: rateKind, RateFrom: rateFrom,
		}
		edit.APR = &nextAPR
		if rng.IntN(3) != 0 {
			targetOwed := principal - (rng.Int64N(10)+1)*100*scale
			if targetOwed < scale {
				targetOwed = scale
			}
			balDay := time.Time{}
			if rng.IntN(2) == 0 {
				balDay = utcDay(year, time.March, 15) // past balance day
			}
			bal := accounts.BalanceUpdate{
				EntryID: fmt.Sprintf("bal-%d", trial),
				Target:  money.New(targetOwed, cur),
				Owed:    true,
				Day:     balDay,
			}
			edit.Balance = &bal
		}

		prev, err := host.Accounts.PreviewEdit(ctx, edit)
		if err != nil {
			t.Fatalf("trial %d PreviewEdit: %v", trial, err)
		}
		beforeTables := dumpNonHistoryTables(t, ctx, app)
		beforeParts := map[string]int64{}
		for _, tx := range app.Transactions() {
			if strings.HasPrefix(tx.ID, repay.InterestPrefix+"loan-") || strings.HasPrefix(tx.ID, repay.IncludedPrefix+"loan-") {
				beforeParts[tx.ID] = tx.Amount.Amount
			}
		}
		rec, err := host.Accounts.Edit(ctx, edit)
		if err != nil {
			t.Fatalf("trial %d Accounts.Edit: %v", trial, err)
		}
		afterParts := map[string]int64{}
		for _, tx := range app.Transactions() {
			if strings.HasPrefix(tx.ID, repay.InterestPrefix+"loan-") || strings.HasPrefix(tx.ID, repay.IncludedPrefix+"loan-") {
				afterParts[tx.ID] = tx.Amount.Amount
			}
		}
		changedMonths := map[string]bool{}
		var actualDelta int64
		for id, oldAmt := range beforeParts {
			newAmt := afterParts[id]
			if newAmt == oldAmt {
				continue
			}
			m, ok := strings.CutPrefix(id, repay.InterestPrefix+"loan-")
			if !ok {
				m, _ = strings.CutPrefix(id, repay.IncludedPrefix+"loan-")
			}
			changedMonths[m] = true
			// In LiabilityNegativeOwed, more negative = more owed (delta = old - new).
			// In LiabilityPositiveOwed, more positive = more owed (delta = new - old).
			if sign == domain.LiabilityPositiveOwed {
				actualDelta += newAmt - oldAmt
			} else {
				actualDelta += oldAmt - newAmt
			}
		}
		if prev.Months != len(changedMonths) || prev.OwedChange.Amount != actualDelta {
			t.Fatalf("trial %d (%s, %v, kind=%s, bal=%v): PreviewEdit=(Months=%d, OwedChange=%d) != Edit=(Months=%d, delta=%d)",
				trial, cur, sign, rateKind, edit.Balance != nil, prev.Months, prev.OwedChange.Amount, len(changedMonths), actualDelta)
		}
		assertUndoRedoAndReload(t, ctx, app, host, fmt.Sprintf("trial %d Accounts.Edit", trial), beforeTables, rec)
	}
}

// TestTimezoneCachesAndAccountsPageBaseRandom verifies that all timezone-sensitive kernel.Cached
// answers (including accounts.pageBase, artifacts.fileUses, rules.tryPast, allocation, debt,
// health, recurring.review, studio, tasks, assistant) stay warm==cold across same-day unnamed
// FixedZone shifts and DST transitions, with zero undeclared table reads under VerifyReads.
func TestTimezoneCachesAndAccountsPageBaseRandom(t *testing.T) {
	ctx := t.Context()
	zones := []*time.Location{
		time.FixedZone("", -5*3600),
		time.FixedZone("", +5*3600),
		time.FixedZone("", -8*3600),
		time.FixedZone("", +9*3600),
		time.UTC,
	}
	if ny, err := time.LoadLocation("America/New_York"); err == nil {
		zones = append(zones, ny)
	}

	app, err := appstate.New(io.Discard, false)
	if err != nil {
		t.Fatal(err)
	}
	curNow := time.Date(2026, time.March, 8, 1, 30, 0, 0, zones[0])
	nowFn := func() time.Time { return curNow }
	app.SetClock(nowFn)
	host, err := New(app, Options{})
	if err != nil {
		t.Fatal(err)
	}

	seedRandomHousehold(t, app, curNow, "USD", "VND")
	// Add an artifact attached near UTC midnight so RecordedDay differs between -5h and +5h,
	// plus a transaction near month boundary UTC midnight for rules.TryPast.
	attachedAt := time.Date(2026, time.March, 1, 23, 30, 0, 0, time.UTC)
	if _, err := host.Kernel.Do(ctx, kernel.Command{Name: "test.tzseed", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
		if err := kernel.Put(tx, kernel.Artifacts, domain.Artifact{ID: "art-tz", Name: "Slip", Kind: "receipt", CreatedAt: attachedAt}); err != nil {
			return err
		}
		a, ok, err := kernel.Get(tx, kernel.Accounts, "a-chk")
		if err != nil || !ok {
			return fmt.Errorf("a-chk missing: %v", err)
		}
		a.DocRefs = []domain.AccountDocRef{{ArtifactID: "art-tz", AttachedAt: attachedAt}}
		a.BalanceAsOf = time.Date(2026, time.March, 7, 23, 30, 0, 0, time.UTC)
		if err := kernel.Put(tx, kernel.Accounts, a); err != nil {
			return err
		}
		return kernel.Put(tx, kernel.Transactions, domain.Transaction{
			ID: "tx-tz-edge", AccountID: "a-chk", Payee: "Corner Store", Desc: "Corner Store",
			Date:   time.Date(2025, time.March, 31, 23, 30, 0, 0, time.UTC),
			Amount: money.New(-15_00, "USD"),
		})
	}}); err != nil {
		t.Fatal(err)
	}

	// Same-day unnamed offset shifts + DST spring-forward (Mar 8) and fall-back (Nov 1).
	moments := []time.Time{
		time.Date(2026, time.March, 8, 12, 0, 0, 0, zones[0]), // FixedZone("", -5h)
		time.Date(2026, time.March, 8, 12, 0, 0, 0, zones[1]), // FixedZone("", +5h) — same day, same Location().String() == ""
		time.Date(2026, time.March, 8, 12, 0, 0, 0, zones[2]), // FixedZone("", -8h)
		time.Date(2026, time.March, 8, 12, 0, 0, 0, zones[3]), // FixedZone("", +9h)
		time.Date(2026, time.March, 9, 0, 15, 0, 0, zones[0]), // midnight crossing
		time.Date(2026, time.November, 1, 1, 30, 0, 0, zones[len(zones)-1]),
		time.Date(2026, time.November, 1, 12, 30, 0, 0, zones[len(zones)-1]),
	}
	for i, m := range moments {
		curNow = m
		label := fmt.Sprintf("moment-%d(%s)", i, dateutil.DayZoneKey(m))
		_, cold := cloneColdHost(t, app, nowFn, "")

		// New accounts.pageBase cache across views + Checks.
		for _, v := range []accounts.View{{}, {By: accounts.ByBank}, {By: accounts.ByGroup}, {Archived: true}, {MemberID: "m1"}, {Search: "check"}} {
			wp, wErr := host.Accounts.Page(ctx, v)
			cp, cErr := cold.Accounts.Page(ctx, v)
			assertWarmMatchesCold(t, fmt.Sprintf("%s Accounts.Page(%+v)", label, v), wp, wErr, cp, cErr)
		}
		wc, wErr := host.Accounts.Checks(ctx)
		cc, cErr := cold.Accounts.Checks(ctx)
		assertWarmMatchesCold(t, label+" Accounts.Checks", wc, wErr, cc, cErr)

		wf, wErr := host.Artifacts.File(ctx, "art-tz")
		cf, cErr := cold.Artifacts.File(ctx, "art-tz")
		assertWarmMatchesCold(t, label+" Artifacts.File", wf, wErr, cf, cErr)

		wr, wErr := host.Rules.TryPast(ctx, rules.Past{Since: rules.LastTwelveMonths, How: rules.Fill})
		cr, cErr := cold.Rules.TryPast(ctx, rules.Past{Since: rules.LastTwelveMonths, How: rules.Fill})
		assertWarmMatchesCold(t, label+" Rules.TryPast", wr, wErr, cr, cErr)

		wi, wErr := host.Assistant.Insights(ctx)
		ci, cErr := cold.Assistant.Insights(ctx)
		assertWarmMatchesCold(t, label+" Assistant.Insights", wi, wErr, ci, cErr)

		compareAllCachedQueries(t, ctx, host, app, nowFn, "", label)
	}
}

// TestBudgetsCarryCapSpreadAndMidPeriodRandom checks rollover carry-in caps separate from
// one-period boosts (78bc2c43d), currency-scaled SuggestTrueUps (66219c62f), transfer-paid bills
// in Why over & Home (7a42087c3, 394963aad), SpreadSavings FX floor conservation (5aa9c4dda), and
// mid-period EffectiveFrom across cadences, currencies, leap days, and readers (019d3bc28).
func TestBudgetsCarryCapSpreadAndMidPeriodRandom(t *testing.T) {
	t.Parallel()
	rng := rand.New(rand.NewPCG(20261227, 8103))
	ctx := t.Context()

	t.Run("rollover_cap_separate_from_boost_and_undo", func(t *testing.T) {
		currencies := []string{"USD", "JPY", "KWD"}
		scales := map[string]int64{"USD": 100, "JPY": 1, "KWD": 1000}

		for trial := range 25 {
			cur := currencies[rng.IntN(len(currencies))]
			scale := scales[cur]
			capPeriods := rng.IntN(3) + 1
			baseAmt := (rng.Int64N(40) + 10) * 10 * scale
			boost1 := (rng.Int64N(30) - 5) * 10 * scale
			boost2 := (rng.Int64N(30) + 5) * 10 * scale
			spend1 := rng.Int64N(baseAmt/2 + 1)
			spend2 := rng.Int64N(baseAmt/2 + 1)

			// Independent simple rollover calculation: surplus carry-in capped at capPeriods * Base (never Base + Boost).
			var carry int64
			for idx, step := range []struct{ base, boost, spend int64 }{
				{baseAmt, boost1, spend1},
				{baseAmt, boost2, spend2},
				{baseAmt, 0, 0},
			} {
				if idx > 0 && capPeriods > 0 {
					ceiling := int64(capPeriods) * step.base
					if carry > ceiling {
						carry = ceiling
					}
				}
				eff := step.base + step.boost + carry
				carry = eff - step.spend
			}
			// Also compute expected period 2 (Feb) & period 3 (Mar) state directly.
			carryIntoFeb := baseAmt + boost1 - spend1
			if carryIntoFeb > int64(capPeriods)*baseAmt {
				carryIntoFeb = int64(capPeriods) * baseAmt
			}
			febEff := baseAmt + boost2 + carryIntoFeb
			carryIntoMar := febEff - spend2
			if carryIntoMar > int64(capPeriods)*baseAmt {
				carryIntoMar = int64(capPeriods) * baseAmt
			}
			marEff := baseAmt + carryIntoMar

			app, host := emptyHost(t)
			now := time.Date(2026, time.March, 15, 12, 0, 0, 0, time.UTC)
			app.SetClock(func() time.Time { return now })
			s := app.Settings()
			s.BaseCurrency = cur
			if err := app.PutSettings(s); err != nil {
				t.Fatal(err)
			}
			if _, err := host.Budgets.SetMethod(ctx, budgets.Envelope); err != nil {
				t.Fatal(err)
			}
			if err := app.PutAccount(domain.Account{
				ID: "chk", Name: "Checking", Class: domain.ClassAsset, Type: domain.TypeChecking,
				Currency: cur, OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared,
				OpeningBalance: money.New(baseAmt*20, cur),
			}); err != nil {
				t.Fatal(err)
			}
			if err := app.PutCategory(domain.Category{ID: "food", Name: "Food", Kind: domain.KindExpense}); err != nil {
				t.Fatal(err)
			}
			if _, err := host.Kernel.Do(ctx, kernel.Command{Name: "test.seedBudget", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
				return kernel.Put(tx, kernel.Budgets, domain.Budget{
					ID: "b-food", Name: "Food", CategoryID: "food", Period: domain.PeriodMonthly,
					Limit: money.New(baseAmt, cur), Scope: domain.ScopeShared, OwnerID: domain.GroupOwnerID,
					Rollover: true, RolloverCapPeriods: capPeriods,
					RolloverStart: utcDay(2026, time.January, 1),
					EffectiveFrom: utcDay(2026, time.January, 1),
					PeriodBoosts: map[string]int64{
						"2026-01-01": boost1,
						"2026-02-01": boost2,
					},
				})
			}}); err != nil {
				t.Fatal(err)
			}
			if spend1 > 0 {
				if err := app.PutTransaction(domain.Transaction{
					ID: "t1", AccountID: "chk", CategoryID: "food", Payee: "Shop", Desc: "Shop",
					Date: utcDay(2026, time.January, 10), Amount: money.New(-spend1, cur),
				}); err != nil {
					t.Fatal(err)
				}
			}
			if spend2 > 0 {
				if err := app.PutTransaction(domain.Transaction{
					ID: "t2", AccountID: "chk", CategoryID: "food", Payee: "Shop", Desc: "Shop",
					Date: utcDay(2026, time.February, 10), Amount: money.New(-spend2, cur),
				}); err != nil {
					t.Fatal(err)
				}
			}

			marPage, err := host.Budgets.Page(ctx, budgets.View{From: utcDay(2026, time.March, 1), To: utcDay(2026, time.March, 31)})
			if err != nil {
				t.Fatalf("trial %d Page: %v", trial, err)
			}
			line := marPage.Budgets[0]
			if line.CarriedIn.Amount != carryIntoMar || line.Limit.Amount != marEff {
				t.Fatalf("trial %d (%s cap=%d): CarriedIn=%d Limit=%d, want %d / %d",
					trial, cur, capPeriods, line.CarriedIn.Amount, line.Limit.Amount, carryIntoMar, marEff)
			}

			// Raise this period (March) by +delta: CarryIn must NOT jump up even when carry-in was capped!
			delta := (rng.Int64N(10) + 1) * 10 * scale
			beforeRaise := dumpNonHistoryTables(t, ctx, app)
			rec, err := host.Budgets.Raise(ctx, budgets.Raise{
				ID: "b-food", Stamp: line.Stamp, Day: now,
				Amount: money.New(delta, cur), ForGood: false,
			})
			if err != nil {
				t.Fatalf("trial %d Raise: %v", trial, err)
			}
			afterPage, err := host.Budgets.Page(ctx, budgets.View{From: utcDay(2026, time.March, 1), To: utcDay(2026, time.March, 31)})
			if err != nil {
				t.Fatal(err)
			}
			if afterPage.Budgets[0].CarriedIn.Amount != carryIntoMar || afterPage.Budgets[0].Limit.Amount != marEff+delta {
				t.Fatalf("trial %d after this-period Raise(+%d): CarriedIn=%d Limit=%d, want %d / %d",
					trial, delta, afterPage.Budgets[0].CarriedIn.Amount, afterPage.Budgets[0].Limit.Amount, carryIntoMar, marEff+delta)
			}
			assertUndoRedoAndReload(t, ctx, app, host, fmt.Sprintf("rollover trial %d", trial), beforeRaise, rec)
		}
	})

	t.Run("suggest_trueups_scaled_by_currency_decimals", func(t *testing.T) {
		currencies := []struct {
			code string
			unit int64
		}{
			{"JPY", 1},
			{"USD", 100},
			{"KWD", 1000},
		}
		now := utcDay(2026, time.June, 15)
		cats := []domain.Category{{ID: "food", Name: "Food", Kind: domain.KindExpense}}

		for trial := range 60 {
			c := currencies[rng.IntN(len(currencies))]
			rates := currency.Rates{Base: c.code}
			limit := (rng.Int64N(200) + 10) * c.unit
			// Trailing 3 complete months: Mar, Apr, May 2026.
			var txns []domain.Transaction
			var sum int64
			for m := range 3 {
				spend := (rng.Int64N(300)+5)*c.unit + rng.Int64N(c.unit)
				sum += spend
				txns = append(txns, domain.Transaction{
					ID: fmt.Sprintf("t-%d-%d", trial, m), AccountID: "chk", CategoryID: "food",
					Date: utcDay(2026, time.Month(3+m), 10), Amount: money.New(-spend, c.code),
				})
			}
			b := domain.Budget{
				ID: "b1", Name: "Food", CategoryID: "food", Period: domain.PeriodMonthly,
				Limit: money.New(limit, c.code),
			}
			got, err := budgeting.SuggestTrueUps([]domain.Budget{b}, budgeting.NewNettedLedger(txns), cats, now, rates)
			if err != nil {
				t.Fatalf("trial %d: %v", trial, err)
			}

			// Slow independent oracle.
			learned, _ := money.MulDiv(sum, 1, 3, money.RoundHalfAwayFromZero)
			threshold, _ := money.MulDiv(limit, 11000, 10000, money.RoundTowardZero)
			wantSuggested := false
			var wantNew int64
			if learned >= threshold {
				units, _ := money.MulDiv(learned, 1, c.unit, money.RoundHalfAwayFromZero)
				wantNew = units * c.unit
				if wantNew-limit >= 10*c.unit {
					wantSuggested = true
				}
			}
			if wantSuggested != (len(got) == 1) {
				t.Fatalf("trial %d (%s limit=%d learned=%d): got len=%d (%+v), wantSuggested=%v (wantNew=%d)",
					trial, c.code, limit, learned, len(got), got, wantSuggested, wantNew)
			}
			if wantSuggested && got[0].SuggestedMinor != wantNew {
				t.Fatalf("trial %d (%s): SuggestedMinor=%d, want %d", trial, c.code, got[0].SuggestedMinor, wantNew)
			}
		}
	})

	t.Run("spread_savings_fx_floor_conservation_and_undo", func(t *testing.T) {
		fxQuotes := map[string]float64{
			"EUR": 1.13,
			"JPY": 0.0067,
			"KWD": 3.25,
			"VND": 0.00004,
		}
		rates := currency.Rates{Base: "USD", Rates: currency.Quotes(fxQuotes)}

		for trial := range 25 {
			app, host := emptyHost(t)
			now := time.Date(2026, time.April, 15, 12, 0, 0, 0, time.UTC)
			app.SetClock(func() time.Time { return now })
			s := app.Settings()
			s.BaseCurrency = "USD"
			s.FXRates = currency.Quotes(fxQuotes)
			_ = app.PutSettings(s)

			acctCurs := []string{"USD", "EUR", "JPY", "KWD"}
			nAccts := rng.IntN(3) + 2
			var picks []budgets.MonthlySavings
			chosenCurs := make(map[string]string)
			for i := range nAccts {
				id := fmt.Sprintf("sav-%d", i)
				c := acctCurs[rng.IntN(len(acctCurs))]
				chosenCurs[id] = c
				_ = app.PutAccount(domain.Account{
					ID: id, Name: "Sav " + id, Class: domain.ClassAsset, Type: domain.TypeSavings,
					Currency: c, OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared,
				})
				picks = append(picks, budgets.MonthlySavings{AccountID: id, Amount: money.Zero(c)})
			}
			// Include tiny amounts (1..5 cents) and normal amounts ($1..$500).
			var amt int64
			if trial < 6 {
				amt = int64(trial + 1)
			} else {
				amt = rng.Int64N(50000) + 100
			}
			before := dumpNonHistoryTables(t, ctx, app)
			rec, err := host.Budgets.SpreadSavings(ctx, budgets.Spread{
				Amount:   money.New(amt, "USD"),
				Accounts: picks,
			})
			if err != nil {
				if !strings.Contains(err.Error(), budgets.ProblemTooSmall) {
					t.Fatalf("spread trial %d of %d cents: %v, want it to say that this is too small", trial, amt, err)
				}
				assertTablesEqual(t, fmt.Sprintf("spread trial %d refused", trial), before, dumpNonHistoryTables(t, ctx, app))
				continue
			}

			// Verify exact rational base value of all added savings <= amt USD cents!
			var exactBaseSum money.Rate
			var positiveCount int
			for _, p := range picks {
				a, ok, err := app.Store().GetAccount(p.AccountID)
				if err != nil || !ok {
					t.Fatal(err)
				}
				if a.MonthlySavings.Amount < 0 {
					t.Fatalf("trial %d negative savings %v", trial, a.MonthlySavings)
				}
				if a.MonthlySavings.Amount == 0 {
					continue
				}
				positiveCount++
				cur := a.Currency
				whole := rates.TwoDecimals.Whole(cur)
				if cur == "USD" {
					exactBaseSum = exactBaseSum.Add(mustRate(a.MonthlySavings.Amount, 1))
				} else {
					exactAmt := mustRate(a.MonthlySavings.Amount*100, whole)
					exactBaseSum = exactBaseSum.Add(exactAmt.Mul(rates.Rates[cur]))
				}
			}
			if positiveCount == 0 {
				t.Fatalf("trial %d SpreadSavings succeeded with 0 positive shares", trial)
			}
			if exactBaseSum.Cmp(mustRate(amt, 1)) > 0 {
				t.Fatalf("trial %d exact added USD cents %s > requested %d", trial, exactBaseSum, amt)
			}
			assertUndoRedoAndReload(t, ctx, app, host, fmt.Sprintf("spread trial %d", trial), before, rec)
		}
	})

	t.Run("why_over_paid_by_transfer_and_home_parity", func(t *testing.T) {
		currencies := []string{"USD", "JPY", "KWD"}
		scales := map[string]int64{"USD": 100, "JPY": 1, "KWD": 1000}

		for trial := range 20 {
			cur := currencies[rng.IntN(len(currencies))]
			scale := scales[cur]
			limit := (rng.Int64N(40) + 20) * 10 * scale
			billAmt := limit + (rng.Int64N(15)+5)*10*scale // pushes budget over via transfer
			expSpend := rng.Int64N(limit/4 + 1)
			// Test early (Apr 3), active (Apr 15), and ended (May 5 viewing April) periods.
			now := []time.Time{
				time.Date(2026, time.April, 3, 12, 0, 0, 0, time.UTC),
				time.Date(2026, time.April, 15, 12, 0, 0, 0, time.UTC),
				time.Date(2026, time.May, 5, 12, 0, 0, 0, time.UTC),
			}[trial%3]

			app, host := emptyHost(t)
			app.SetClock(func() time.Time { return now })
			s := app.Settings()
			s.BaseCurrency = cur
			if err := app.PutSettings(s); err != nil {
				t.Fatal(err)
			}
			_ = app.PutAccount(domain.Account{ID: "chk", Name: "Checking", Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: cur, OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared, OpeningBalance: money.New(limit*20, cur)})
			_ = app.PutAccount(domain.Account{ID: "loan", Name: "Car Loan", Class: domain.ClassLiability, Type: domain.TypeLoan, Currency: cur, OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared, OpeningBalance: money.New(-limit*10, cur), LiabilitySign: domain.LiabilityNegativeOwed})
			_ = app.PutCategory(domain.Category{ID: "auto", Name: "Auto", Kind: domain.KindExpense})
			_ = app.PutBudget(domain.Budget{ID: "b-auto", Name: "Auto", CategoryID: "auto", Period: domain.PeriodMonthly, Limit: money.New(limit, cur), Scope: domain.ScopeShared, OwnerID: domain.GroupOwnerID})
			_ = app.PutRecurring(domain.Recurring{ID: "r-car", Label: "Car Loan", AccountID: "chk", CategoryID: "auto", Amount: money.New(-billAmt, cur), Cadence: domain.CadenceMonthly, NextDue: utcDay(2026, time.April, 2)})
			_ = app.PutTransaction(domain.Transaction{ID: "xf-out", AccountID: "chk", TransferAccountID: "loan", TransferGroupID: "tg", Date: utcDay(2026, time.April, 2), Payee: "Car Loan", Desc: "Car Loan", Amount: money.New(-billAmt, cur)})
			_ = app.PutTransaction(domain.Transaction{ID: "xf-in", AccountID: "loan", TransferAccountID: "chk", TransferGroupID: "tg", Date: utcDay(2026, time.April, 2), Payee: "Car Loan", Desc: "Car Loan", Amount: money.New(billAmt, cur)})
			if expSpend > 0 {
				_ = app.PutTransaction(domain.Transaction{ID: "gas", AccountID: "chk", CategoryID: "auto", Date: utcDay(2026, time.April, 2), Payee: "Gas", Desc: "Gas", Amount: money.New(-expSpend, cur)})
			}

			wantOver := expSpend + billAmt - limit
			why, err := host.Budgets.Why(ctx, "b-auto", utcDay(2026, time.April, 10))
			if err != nil {
				t.Fatalf("trial %d Budgets.Why: %v", trial, err)
			}
			if why.Reason != budgets.BillsPaidByTransfer || why.By.Amount != wantOver || len(why.TransferBills) != 1 || why.TransferBills[0].Amount.Amount != billAmt {
				t.Fatalf("trial %d (%s now=%s) Why=%+v, want BillsPaidByTransfer By=%d TransferBills=[%d]",
					trial, cur, now.Format(time.DateOnly), why, wantOver, billAmt)
			}
			if now.Month() == time.April {
				home, err := host.Dashboard.Page(ctx, dashboard.View{Tiles: map[string]widgetcfg.Config{dashboard.TileBudgets: nil}})
				if err != nil {
					t.Fatal(err)
				}
				if home.Tiles.Budgets == nil || home.Tiles.Budgets.Over != 1 || len(home.Tiles.Budgets.Rows) != 1 ||
					home.Tiles.Budgets.Rows[0].Spent.Amount != expSpend+billAmt || home.Tiles.Budgets.Rows[0].Lacking.Amount != wantOver {
					t.Fatalf("trial %d Home budgets=%+v, want Over=1 Spent=%d Lacking=%d", trial, home.Tiles.Budgets, expSpend+billAmt, wantOver)
				}
			}
		}
	})

	t.Run("mid_period_effective_from_random_readers_parity", func(t *testing.T) {
		currencies := []string{"USD", "JPY", "KWD"}
		scales := map[string]int64{"USD": 100, "JPY": 1, "KWD": 1000}
		cadences := []domain.Period{domain.PeriodWeekly, domain.PeriodMonthly, domain.PeriodQuarterly, domain.PeriodYearly}

		for trial := range 25 {
			cur := currencies[rng.IntN(len(currencies))]
			scale := scales[cur]
			year := []int{2024, 2026}[rng.IntN(2)] // 2024 tests leap February!
			month := time.February
			maxDay := 28
			if year == 2024 {
				maxDay = 29
			}
			if rng.IntN(2) == 0 {
				month = time.March
				maxDay = 31
			}
			effDay := rng.IntN(maxDay-1) + 2 // 2..maxDay (strictly mid-period)
			eff := utcDay(year, month, effDay)
			today := eff // keep today inside the starting period so weekly/monthly/quarterly/yearly all view the starting period!
			cad := cadences[rng.IntN(len(cadences))]
			limit := (rng.Int64N(80) + 10) * 10 * scale
			preSpend := (rng.Int64N(10) + 1) * 10 * scale
			postSpend := (rng.Int64N(40) + 1) * 10 * scale
			rollover := rng.IntN(2) == 0

			app, host := emptyHost(t)
			app.SetClock(func() time.Time { return today.Add(12 * time.Hour) })
			s := app.Settings()
			s.BaseCurrency = cur
			_ = app.PutSettings(s)
			_ = app.PutAccount(domain.Account{
				ID: "chk", Name: "Checking", Class: domain.ClassAsset, Type: domain.TypeChecking,
				Currency: cur, OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared,
				OpeningBalance: money.New(limit*20, cur),
			})
			_ = app.PutCategory(domain.Category{ID: "food", Name: "Groceries", Kind: domain.KindExpense})
			pStart, pEnd := budgeting.PeriodRange(cad, eff, time.Sunday)
			b := domain.Budget{
				ID: "b-food", Name: "Groceries", CategoryID: "food", Period: cad,
				Limit: money.New(limit, cur), Scope: domain.ScopeShared, OwnerID: domain.GroupOwnerID,
				EffectiveFrom: eff,
				LimitHistory:  map[string]int64{eff.Format(time.DateOnly): limit},
				Rollover:      rollover,
			}
			if rollover {
				b.RolloverStart = pStart
			}
			_ = app.PutBudget(b)
			_ = app.PutTransaction(domain.Transaction{
				ID: "pre", AccountID: "chk", CategoryID: "food", Payee: "Early", Desc: "Early",
				Date: utcDay(year, month, effDay-1), Amount: money.New(-preSpend, cur),
			})
			_ = app.PutTransaction(domain.Transaction{
				ID: "post", AccountID: "chk", CategoryID: "food", Payee: "Main", Desc: "Main",
				Date: eff, Amount: money.New(-postSpend, cur),
			})

			// Independent calculation of prorated base for the starting period [pStart, pEnd).
			pDays := int64(dateutil.DaysBetween(pStart, pEnd))
			aDays := int64(dateutil.DaysBetween(eff, pEnd))
			wantBase := roundHalfAway(limit, aDays, pDays)
			wantLeft := wantBase - postSpend

			mStart := utcDay(year, month, 1)
			mEnd := mStart.AddDate(0, 1, 0)
			bPage, err := host.Budgets.Page(ctx, budgets.View{From: mStart, To: mEnd.AddDate(0, 0, -1)})
			if err != nil {
				t.Fatalf("trial %d Budgets.Page: %v", trial, err)
			}
			line := bPage.Budgets[0]
			if line.Base.Amount != wantBase || line.Limit.Amount != wantBase || line.Spent.Amount != postSpend || line.Left.Amount != wantLeft {
				t.Fatalf("trial %d (%s %s eff=%s): Page Base=%d Limit=%d Spent=%d Left=%d, want %d/%d/%d/%d",
					trial, cur, cad, eff.Format(time.DateOnly), line.Base.Amount, line.Limit.Amount, line.Spent.Amount, line.Left.Amount,
					wantBase, wantBase, postSpend, wantLeft)
			}
			if bPage.Unbudgeted.Amount.Amount != preSpend {
				t.Fatalf("trial %d Unbudgeted=%d, want preSpend=%d", trial, bPage.Unbudgeted.Amount.Amount, preSpend)
			}

			// Home budgets tile agrees with Budgets.Page on Spent and Limit.
			home, err := host.Dashboard.Page(ctx, dashboard.View{Tiles: map[string]widgetcfg.Config{dashboard.TileBudgets: nil}})
			if err != nil {
				t.Fatalf("trial %d Dashboard.Page: %v", trial, err)
			}
			if home.Tiles.Budgets == nil || len(home.Tiles.Budgets.Rows) != 1 ||
				home.Tiles.Budgets.Rows[0].Limit.Amount != wantBase || home.Tiles.Budgets.Rows[0].Spent.Amount != postSpend {
				t.Fatalf("trial %d Home budgets=%+v, want Limit=%d Spent=%d", trial, home.Tiles.Budgets, wantBase, postSpend)
			}

			// Reports variance agrees on Spent (only post-EffectiveFrom) and monthly adherence agrees for monthly.
			bv := reportview.BuildBudgetVariance([]domain.Budget{b}, budgeting.NewNettedLedger(app.Transactions()), app.Categories(), mStart, mEnd, currency.Rates{Base: cur}, "Uncategorized")
			if len(bv.Report.Rows) != 1 || bv.Report.Rows[0].SpentMinor != postSpend {
				t.Fatalf("trial %d BuildBudgetVariance=%+v, want SpentMinor=%d", trial, bv.Report.Rows, postSpend)
			}

			// Assistant agrees with Budgets.Page (for periods where today is in the starting period).
			if today.Before(pEnd) {
				facts, err := host.Assistant.Answer(ctx, "how is the Groceries budget")
				if err != nil || len(facts) == 0 || facts[0].Kind == assistant.CannotSay {
					t.Fatalf("trial %d Assistant=%+v (%v), want budget answer", trial, facts, err)
				}
				wantAbs := wantLeft
				if wantAbs < 0 {
					wantAbs = -wantAbs
				}
				if facts[0].Amount.Amount != wantAbs {
					t.Fatalf("trial %d Assistant Amount=%d, want %d", trial, facts[0].Amount.Amount, wantAbs)
				}
			}
		}
	})
}

// TestMoneyBackCrossSurfaceAndUndoRandom builds 20 random multi-currency (0/2/3 decimals + missing
// FX), multi-member, leap-day/month households with unlinked MoneyBack, over-refunded categories
// and days, split MoneyBack, cross-month linked refund pairs, transfers, excluded rows, and future
// rows, comparing 8 live kernel surfaces against a slow independent oracle plus Undo/Redo/Reload/CSV.
func TestMoneyBackCrossSurfaceAndUndoRandom(t *testing.T) {
	t.Parallel()
	rng := rand.New(rand.NewPCG(20261227, 8104))
	ctx := t.Context()

	baseChoices := []struct {
		code string
		unit int64
		fx   map[string]float64
		miss string
	}{
		{"USD", 100, map[string]float64{"EUR": 1.1, "JPY": 0.0067}, "CHF"},
		{"JPY", 1, map[string]float64{"USD": 150.0}, "CHF"},
		{"KWD", 1000, map[string]float64{"USD": 0.308}, "CHF"},
	}

	for trial := range 15 {
		cfg := baseChoices[trial%len(baseChoices)]
		year := []int{2024, 2026}[rng.IntN(2)]
		month := time.February
		maxDay := 28
		if year == 2024 {
			maxDay = 29
		}
		if rng.IntN(2) == 0 {
			month = time.April
			maxDay = 30
		}
		mStart := utcDay(year, month, 1)
		mLast := utcDay(year, month, maxDay)
		today := utcDay(year, month, maxDay-2) // leaves 2 future days inside the month

		app, host := emptyHost(t)
		app.SetClock(func() time.Time { return today.Add(12 * time.Hour) })
		s := app.Settings()
		s.BaseCurrency = cfg.code
		s.FXRates = currency.Quotes(cfg.fx)
		_ = app.PutSettings(s)
		rates := currency.Rates{Base: cfg.code, Rates: currency.Quotes(cfg.fx)}

		_ = app.PutMember(domain.Member{ID: "m1", Name: "Alice", Role: domain.RoleOwner})
		_ = app.PutMember(domain.Member{ID: "m2", Name: "Bob", Role: domain.RoleAdmin})

		foreignCur := ""
		for k := range cfg.fx {
			foreignCur = k
			break
		}
		_ = app.PutAccount(domain.Account{ID: "chk", Name: "Checking", Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: cfg.code, OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared, OpeningBalance: money.New(50000*cfg.unit, cfg.code)})
		_ = app.PutAccount(domain.Account{ID: "sav", Name: "Savings", Class: domain.ClassAsset, Type: domain.TypeSavings, Currency: cfg.code, OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared})
		_ = app.PutAccount(domain.Account{ID: "fx", Name: "Foreign", Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: foreignCur, OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared})
		_ = app.PutAccount(domain.Account{ID: "miss", Name: "MissingFX", Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: cfg.miss, OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared})

		_ = app.PutCategory(domain.Category{ID: "sal", Name: "Salary", Kind: domain.KindIncome})
		_ = app.PutCategory(domain.Category{ID: "shop", Name: "Shopping", Kind: domain.KindExpense})
		_ = app.PutCategory(domain.Category{ID: "off", Name: "Office", Kind: domain.KindExpense, Deductible: true, TaxLine: "18"})
		_ = app.PutCategory(domain.Category{ID: "fun", Name: "Fun", Kind: domain.KindExpense})
		_ = app.PutBudget(domain.Budget{
			ID: "b-shop", Name: "Shopping", CategoryID: "shop", Period: domain.PeriodMonthly,
			Limit: money.New(500*cfg.unit, cfg.code), Scope: domain.ScopeShared, OwnerID: domain.GroupOwnerID,
		})

		var txns []domain.Transaction
		var links []domain.TxnLink
		randDay := func() time.Time { return utcDay(year, month, rng.IntN(maxDay-2)+1) }

		// 1. Regular income
		incAmt := (rng.Int64N(300) + 100) * cfg.unit
		txns = append(txns, domain.Transaction{
			ID: "inc-1", AccountID: "chk", CategoryID: "sal", Payee: "Job", Desc: "Job",
			Date: mStart, Amount: money.New(incAmt, cfg.code), Reviewed: true,
		})
		// 2. Random expenses + unlinked MoneyBack across shop/off/fun (including deliberate over-refund!)
		expCats := []string{"shop", "off", "fun"}
		for i := range 8 {
			cat := expCats[rng.IntN(len(expCats))]
			amt := (rng.Int64N(80) + 5) * cfg.unit
			txns = append(txns, domain.Transaction{
				ID: fmt.Sprintf("exp-%d", i), AccountID: "chk", CategoryID: cat, Payee: "Store", Desc: "Store",
				Date: randDay(), Amount: money.New(-amt, cfg.code), MemberIDs: []string{"m1", "m2"}, Reviewed: true,
			})
		}
		var toggleID string
		for i := range 5 {
			cat := expCats[rng.IntN(len(expCats))]
			amt := (rng.Int64N(100) + 10) * cfg.unit
			id := fmt.Sprintf("mb-%d", i)
			if i == 0 {
				toggleID = id
			}
			txns = append(txns, domain.Transaction{
				ID: id, AccountID: "chk", CategoryID: cat, Payee: "Store", Desc: "Store",
				Date: randDay(), Amount: money.New(amt, cfg.code), MoneyBack: true, MemberIDs: []string{"m1", "m2"}, Reviewed: true,
			})
		}
		// 3. Split MoneyBack across shop + off
		s1, s2 := (rng.Int64N(20)+5)*cfg.unit, (rng.Int64N(20)+5)*cfg.unit
		txns = append(txns, domain.Transaction{
			ID: "mb-split", AccountID: "chk", Payee: "Mega", Desc: "Mega",
			Date: randDay(), Amount: money.New(s1+s2, cfg.code), MoneyBack: true, Reviewed: true,
			Splits: []domain.CategorySplit{
				{CategoryID: "shop", Amount: money.New(s1, cfg.code)},
				{CategoryID: "off", Amount: money.New(s2, cfg.code)},
			},
		})
		// 4. Cross-month linked MoneyBack (purchase in prior month, refund with MoneyBack=true in this month)
		prevBuyDay := mStart.AddDate(0, 0, -5)
		linkAmt := (rng.Int64N(40) + 10) * cfg.unit
		txns = append(txns,
			domain.Transaction{ID: "prev-buy", AccountID: "chk", CategoryID: "shop", Payee: "Web", Desc: "Web", Date: prevBuyDay, Amount: money.New(-linkAmt, cfg.code), Reviewed: true},
			domain.Transaction{ID: "cur-linked-mb", AccountID: "chk", CategoryID: "shop", Payee: "Web", Desc: "Web", Date: randDay(), Amount: money.New(linkAmt, cfg.code), MoneyBack: true, Reviewed: true},
		)
		links = append(links, domain.TxnLink{ID: "l-ref", Kind: domain.TxnLinkRefundPair, TxnIDs: []string{"prev-buy", "cur-linked-mb"}})
		// 5. Foreign-currency MoneyBack + missing-rate MoneyBack + transfer + excluded + future-dated MoneyBack
		fxUnit := rates.TwoDecimals.Whole(foreignCur)
		txns = append(txns,
			domain.Transaction{ID: "mb-fx", AccountID: "fx", CategoryID: "shop", Payee: "Euro", Desc: "Euro", Date: randDay(), Amount: money.New(10*fxUnit, foreignCur), MoneyBack: true, Reviewed: true},
			domain.Transaction{ID: "mb-miss", AccountID: "miss", CategoryID: "off", Payee: "Swiss", Desc: "Swiss", Date: randDay(), Amount: money.New(2500, cfg.miss), MoneyBack: true, Reviewed: true},
			domain.Transaction{ID: "xf-out", AccountID: "chk", TransferAccountID: "sav", TransferGroupID: "tg", Payee: "Sav", Desc: "Sav", Date: randDay(), Amount: money.New(-50*cfg.unit, cfg.code), Reviewed: true},
			domain.Transaction{ID: "xf-in", AccountID: "sav", TransferAccountID: "chk", TransferGroupID: "tg", Payee: "Sav", Desc: "Sav", Date: randDay(), Amount: money.New(50*cfg.unit, cfg.code), MoneyBack: true, Reviewed: true},
			domain.Transaction{ID: "mb-excl", AccountID: "chk", CategoryID: "shop", Payee: "Hide", Desc: "Hide", Date: randDay(), Amount: money.New(30*cfg.unit, cfg.code), MoneyBack: true, ExcludeFromReports: true, Reviewed: true},
			domain.Transaction{ID: "mb-future", AccountID: "chk", CategoryID: "shop", Payee: "Later", Desc: "Later", Date: mLast, Amount: money.New(40*cfg.unit, cfg.code), MoneyBack: true, Reviewed: true},
		)

		for _, tx := range txns {
			if err := app.PutTransaction(tx); err != nil {
				t.Fatalf("trial %d PutTransaction %s: %v", trial, tx.ID, err)
			}
		}
		if _, err := host.Kernel.Do(ctx, kernel.Command{Name: "test.links", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
			for _, l := range links {
				if err := kernel.Put(tx, kernel.TxnLinks, l); err != nil {
					return err
				}
			}
			return nil
		}}); err != nil {
			t.Fatal(err)
		}

		// Independent slow oracle for [mStart, today].
		linkedRefunds := map[string]bool{"cur-linked-mb": true}
		var wantIn, wantOut, wantShop, wantOff int64
		dayIn := map[time.Time]int64{}
		dayNetSpend := map[time.Time]int64{} // negative = spent, positive = net money back
		for _, tx := range txns {
			d := dateutil.CalendarDayUTC(tx.Date)
			if d.Before(mStart) || d.After(today) {
				continue
			}
			if tx.IsTransfer() || tx.IsBalanceCheckpoint() || tx.ExcludeFromReports || linkedRefunds[tx.ID] {
				continue
			}
			if tx.Amount.Currency == cfg.miss {
				continue
			}
			conv, err := rates.Convert(tx.Amount, cfg.code)
			if err != nil {
				t.Fatal(err)
			}
			if tx.IsMoneyBack() {
				wantOut -= conv.Amount
				dayNetSpend[d] += conv.Amount
				if tx.HasSplits() {
					for _, sp := range tx.Splits {
						spConv, _ := rates.Convert(sp.Amount, cfg.code)
						if sp.CategoryID == "shop" {
							wantShop -= spConv.Amount
						} else if sp.CategoryID == "off" {
							wantOff -= spConv.Amount
						}
					}
				} else if tx.CategoryID == "shop" {
					wantShop -= conv.Amount
				} else if tx.CategoryID == "off" {
					wantOff -= conv.Amount
				}
			} else if tx.Amount.IsNegative() {
				wantOut += -conv.Amount
				dayNetSpend[d] += conv.Amount
				if tx.CategoryID == "shop" {
					wantShop += -conv.Amount
				} else if tx.CategoryID == "off" {
					wantOff += -conv.Amount
				}
			} else {
				wantIn += conv.Amount
				dayIn[d] += conv.Amount
			}
		}
		wantKept := wantIn - wantOut

		// 1. Reports.Page
		rPage, err := host.Reports.Page(ctx, kreports.View{Time: kreports.Time{Kind: kreports.Month, From: mStart}})
		if err != nil {
			t.Fatalf("trial %d Reports.Page: %v", trial, err)
		}
		if rPage.In.Amount.Amount != wantIn || rPage.Out.Amount.Amount != wantOut || rPage.Kept.Amount != wantKept ||
			!slices.Equal(rPage.Out.Missing, []string{cfg.miss}) || len(rPage.In.Missing) != 0 {
			t.Fatalf("trial %d (%s) Reports.Page in=%+v out=%+v kept=%+v, want %d/%d/%d miss=%s",
				trial, cfg.code, rPage.In, rPage.Out, rPage.Kept, wantIn, wantOut, wantKept, cfg.miss)
		}

		// 2. Reports.Tax (deductible Office)
		rTax, err := host.Reports.Tax(ctx, year)
		if err != nil {
			t.Fatalf("trial %d Reports.Tax: %v", trial, err)
		}
		if rTax.Deductible.Amount.Amount != wantOff || !slices.Equal(rTax.Deductible.Missing, []string{cfg.miss}) {
			t.Fatalf("trial %d Reports.Tax Deductible=%+v, want %d miss=%s", trial, rTax.Deductible, wantOff, cfg.miss)
		}

		// 3. Dashboard.Page Month tile
		home, err := host.Dashboard.Page(ctx, dashboard.View{Tiles: map[string]widgetcfg.Config{dashboard.TileMonth: nil}})
		if err != nil {
			t.Fatalf("trial %d Dashboard.Page: %v", trial, err)
		}
		if home.Tiles.Month.Income.Amount.Amount != wantIn || home.Tiles.Month.Spending.Amount.Amount != wantOut || home.Tiles.Month.Net.Amount.Amount != wantKept {
			t.Fatalf("trial %d Home Month=%+v, want in=%d out=%d kept=%d", trial, home.Tiles.Month, wantIn, wantOut, wantKept)
		}

		// 4. Budgets.Page
		bPage, err := host.Budgets.Page(ctx, budgets.View{From: mStart, To: mLast})
		if err != nil {
			t.Fatalf("trial %d Budgets.Page: %v", trial, err)
		}
		if bPage.Spent.Amount.Amount != wantShop || bPage.Unbudgeted.Amount.Amount != wantOut-wantShop || bPage.Received.Amount.Amount != wantIn {
			t.Fatalf("trial %d Budgets.Page spent=%d unb=%d recv=%d, want %d/%d/%d",
				trial, bPage.Spent.Amount.Amount, bPage.Unbudgeted.Amount.Amount, bPage.Received.Amount.Amount, wantShop, wantOut-wantShop, wantIn)
		}

		// 5. Transactions.Page & Transactions.Calendar (including DaySum.Back!)
		tPage, err := host.Transactions.Page(ctx, transactions.View{Time: transactions.Time{Kind: transactions.ThisMonth}})
		if err != nil {
			t.Fatalf("trial %d Transactions.Page: %v", trial, err)
		}
		wantPageSpent, wantPageBack := wantOut, int64(0)
		if wantOut < 0 {
			wantPageSpent, wantPageBack = 0, -wantOut
		}
		if tPage.Answer.In.Amount.Amount != wantIn || tPage.Answer.Spent.Amount.Amount != wantPageSpent || tPage.Answer.Back.Amount.Amount != wantPageBack {
			t.Fatalf("trial %d Transactions.Page Answer=%+v, want in=%d spent=%d back=%d", trial, tPage.Answer, wantIn, wantPageSpent, wantPageBack)
		}
		cal, err := host.Transactions.Calendar(ctx, transactions.View{Time: transactions.Time{Kind: transactions.ThisMonth}})
		if err != nil {
			t.Fatalf("trial %d Transactions.Calendar: %v", trial, err)
		}
		for _, ds := range cal.Days {
			if ds.Day.Before(mStart) || ds.Day.After(today) {
				continue
			}
			wIn := dayIn[ds.Day]
			net := dayNetSpend[ds.Day]
			var wSpent, wBack int64
			if net > 0 {
				wBack = net
			} else {
				wSpent = -net
			}
			wTotal := wIn - wSpent + wBack
			if ds.In.Amount.Amount != wIn || ds.Spent.Amount.Amount != wSpent || ds.Back.Amount.Amount != wBack || ds.Total.Amount.Amount != wTotal {
				t.Fatalf("trial %d Calendar %s got=(in:%d spent:%d back:%d total:%d), want=(%d %d %d %d)",
					trial, ds.Day.Format(time.DateOnly), ds.In.Amount.Amount, ds.Spent.Amount.Amount, ds.Back.Amount.Amount, ds.Total.Amount.Amount,
					wIn, wSpent, wBack, wTotal)
			}
		}

		// 6. Categories.Page
		cPage, err := host.Categories.Page(ctx, categories.View{})
		if err != nil {
			t.Fatalf("trial %d Categories.Page: %v", trial, err)
		}
		if cPage.Spending.Total.Amount.Amount != wantOut || cPage.Income.Total.Amount.Amount != wantIn {
			t.Fatalf("trial %d Categories.Page spending=%d income=%d, want %d/%d",
				trial, cPage.Spending.Total.Amount.Amount, cPage.Income.Total.Amount.Amount, wantOut, wantIn)
		}

		// 7. SetMoneyBack(false) -> verify figures shift -> Undo -> Redo -> Reload -> CSV round-trip
		det, err := host.Transactions.Transaction(ctx, toggleID)
		if err != nil {
			t.Fatal(err)
		}
		beforeToggle := dumpNonHistoryTables(t, ctx, app)
		rec, err := host.Transactions.SetMoneyBack(ctx, det.Ref, false)
		if err != nil {
			t.Fatal(err)
		}
		delta := det.Amount.Amount
		rAfter, err := host.Reports.Page(ctx, kreports.View{Time: kreports.Time{Kind: kreports.Month, From: mStart}})
		if err != nil {
			t.Fatal(err)
		}
		if rAfter.In.Amount.Amount != wantIn+delta || rAfter.Out.Amount.Amount != wantOut+delta {
			t.Fatalf("trial %d after SetMoneyBack(false): in=%d out=%d, want %d/%d",
				trial, rAfter.In.Amount.Amount, rAfter.Out.Amount.Amount, wantIn+delta, wantOut+delta)
		}
		assertUndoRedoAndReload(t, ctx, app, host, fmt.Sprintf("moneyBack trial %d", trial), beforeToggle, rec)

		// CSV export + import round-trip preserves MoneyBack and older CSV without money_back loads false.
		csvFile, err := host.Transactions.Export(ctx, transactions.View{Time: transactions.Time{Kind: transactions.AllDays}}, nil)
		if err != nil {
			t.Fatal(err)
		}
		parsed, err := store.TransactionsFromCSV(csvFile.Data, cfg.code, rates.TwoDecimals)
		if err != nil {
			t.Fatalf("trial %d TransactionsFromCSV: %v", trial, err)
		}
		origByID := map[string]bool{}
		for _, tx := range app.Transactions() {
			origByID[tx.ID] = tx.MoneyBack
		}
		for _, row := range parsed {
			if row.MoneyBack != origByID[row.ID] {
				t.Fatalf("trial %d CSV round-trip %s: MoneyBack=%v, want %v", trial, row.ID, row.MoneyBack, origByID[row.ID])
			}
		}
	}

	// Older JSON without moneyBack field loads cleanly with MoneyBack=false.
	const olderJSON = `{"version":3,"household":{"id":"h","name":"Old","baseCurrency":"USD"},"accounts":[{"id":"chk","name":"Checking","ownerId":"shared","scope":"shared","class":"asset","type":"checking","currency":"USD"}],"transactions":[{"id":"t1","accountId":"chk","date":"2026-04-05T00:00:00Z","payee":"Pay","desc":"Pay","amount":{"amount":5000,"currency":"USD"}}]}`
	ds, err := store.Import([]byte(olderJSON))
	if err != nil {
		t.Fatalf("Import older JSON: %v", err)
	}
	if len(ds.Transactions) != 1 || ds.Transactions[0].MoneyBack {
		t.Fatalf("older JSON MoneyBack = %+v, want false", ds.Transactions)
	}
}

// TestTypedQuotesGoalsBulkCreditAndDashboardRandom checks ParseQuote space/comma rules (ad0de0d45),
// Goals.Proposal multi-currency remainder conservation (1443328a5), Transactions.PreviewChange for
// reconciled counterpart transfer legs (a4c51cb10), Credit exact weak-currency utilization (119e795bb),
// all-overdrawn cash accounts on Allocation & Home Forecast (98ca84e9c, 8b72efcf8), comingAfter with
// missing rate (99025f1eb), Reports.EditTax MaxMinor guard (8cffa425c), and NextBillDay (59d80dd9c).
func TestTypedQuotesGoalsBulkCreditAndDashboardRandom(t *testing.T) {
	t.Parallel()
	rng := rand.New(rand.NewPCG(20261227, 8105))
	ctx := t.Context()

	t.Run("parse_quote_random_spaces_and_commas", func(t *testing.T) {
		spaces := []string{" ", "\u00a0", "\u202f"}
		for i := range 200 {
			sp := spaces[rng.IntN(len(spaces))]
			// 1. Spaced fractional digits must ALWAYS be refused.
			w := rng.IntN(999) + 1
			d1, d2, d3 := rng.IntN(10), rng.IntN(10), rng.IntN(10)
			sep := []string{".", ","}[rng.IntN(2)]
			badFrac := fmt.Sprintf("%d%s%d%s%d%d", w, sep, d1, sp, d2, d3)
			if r, err := currency.ParseQuote(badFrac); !errors.Is(err, currency.ErrNotAQuote) || r.Sign() != 0 {
				t.Fatalf("case %d: ParseQuote(%q) = (%s, %v), want ErrNotAQuote", i, badFrac, r, err)
			}
			// 2. Ambiguous 1..3 non-zero digits + comma + 3 digits must ALWAYS be refused.
			ambig := fmt.Sprintf("%d,%d%d%d", w, d1, d2, d3)
			if r, err := currency.ParseQuote(ambig); !errors.Is(err, currency.ErrNotAQuote) || r.Sign() != 0 {
				t.Fatalf("case %d: ParseQuote(%q) = (%s, %v), want ErrNotAQuote", i, ambig, r, err)
			}
			// 3. A rate is read as every amount field reads: "1,234.567" exactly, and "1 234,567" not at all.
			g1 := rng.IntN(999) + 1
			g2 := rng.IntN(1000)
			spaced := fmt.Sprintf("%d%s%03d,%d%d%d", g1, sp, g2, d1, d2, d3)
			if r, err := currency.ParseQuote(spaced); !errors.Is(err, currency.ErrNotAQuote) || r.Sign() != 0 {
				t.Fatalf("case %d: ParseQuote(%q) = (%s, %v), want ErrNotAQuote", i, spaced, r, err)
			}
			good := fmt.Sprintf("%d,%03d.%d%d%d", g1, g2, d1, d2, d3)
			wantNum := int64(g1*1000+g2)*1000 + int64(d1*100+d2*10+d3)
			got, err := currency.ParseQuote(good)
			if err != nil {
				t.Fatalf("case %d: ParseQuote(%q) unexpected err: %v", i, good, err)
			}
			want := mustRate(wantNum, 1000)
			if got.Cmp(want) != 0 {
				t.Fatalf("case %d: ParseQuote(%q) = %s, want %s", i, good, got, want)
			}
			// 4. Irregular whole grouping (e.g. "1 23,456") must be refused.
			badWhole := fmt.Sprintf("%d%s%02d,%d%d%d", rng.IntN(9)+1, sp, rng.IntN(100), d1, d2, d3)
			if r, err := currency.ParseQuote(badWhole); !errors.Is(err, currency.ErrNotAQuote) || r.Sign() != 0 {
				t.Fatalf("case %d: ParseQuote(%q) = (%s, %v), want ErrNotAQuote", i, badWhole, r, err)
			}
		}
	})

	t.Run("goals_proposal_fx_remainder_conservation", func(t *testing.T) {
		fxQuotes := map[string]float64{"KWD": 3.25, "EUR": 1.13, "JPY": 0.0067}
		rates := currency.Rates{Base: "USD", Rates: currency.Quotes(fxQuotes)}
		for trial := range 20 {
			app, host := emptyHost(t)
			now := time.Date(2026, time.April, 15, 12, 0, 0, 0, time.UTC)
			app.SetClock(func() time.Time { return now })
			s := app.Settings()
			s.BaseCurrency = "USD"
			s.FXRates = currency.Quotes(fxQuotes)
			_ = app.PutSettings(s)

			// Seed small free cash so foreign goal #1 hits the p.free cap and leaves a base remainder for USD goal #2.
			cash := (rng.Int64N(50) + 5) * 100 // $5..$54
			_ = app.PutAccount(domain.Account{ID: "chk", Name: "USD", Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "USD", OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared, OpeningBalance: money.New(cash, "USD")})
			_ = app.PutAccount(domain.Account{ID: "kwd", Name: "KWD", Class: domain.ClassAsset, Type: domain.TypeSavings, Currency: "KWD", OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared, OpeningBalance: money.New(500_000, "KWD")})
			_ = app.PutGoal(domain.Goal{ID: "g1", Name: "First KWD", AccountID: "kwd", TargetAmount: money.New(200_000, "KWD"), MonthlyContribution: money.New(100_000, "KWD"), FundingOrder: 1, OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared})
			_ = app.PutGoal(domain.Goal{ID: "g2", Name: "Second USD", AccountID: "chk", TargetAmount: money.New(500_00, "USD"), MonthlyContribution: money.New(50_00, "USD"), FundingOrder: 2, OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared})

			prop, err := host.Goals.Proposal(ctx, goals.ProposalAsk{})
			if err != nil {
				t.Fatalf("trial %d Proposal: %v", trial, err)
			}
			var totalBase int64
			for _, row := range prop.Rows {
				if row.Amount != nil && row.Amount.IsPositive() {
					conv, err := rates.Convert(*row.Amount, "USD")
					if err != nil {
						t.Fatal(err)
					}
					totalBase += conv.Amount
				}
			}
			if totalBase > prop.Free.Amount.Amount {
				t.Fatalf("trial %d total proposed base %d > free %d", trial, totalBase, prop.Free.Amount.Amount)
			}
		}
	})

	t.Run("preview_change_reconciled_counterpart_transfer_legs", func(t *testing.T) {
		for trial := range 15 {
			app, host := emptyHost(t)
			now := time.Date(2026, time.April, 20, 12, 0, 0, 0, time.UTC)
			app.SetClock(func() time.Time { return now })
			s := app.Settings()
			s.BaseCurrency = "USD"
			if err := app.PutSettings(s); err != nil {
				t.Fatal(err)
			}
			recAt := utcDay(2026, time.April, 15)
			recChk := rng.IntN(2) == 0
			recSav := rng.IntN(2) == 0

			chk := domain.Account{ID: "chk", Name: "Chk", Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "USD", OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared}
			sav := domain.Account{ID: "sav", Name: "Sav", Class: domain.ClassAsset, Type: domain.TypeSavings, Currency: "USD", OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared}
			if recChk {
				chk.Reconciliations = []domain.Reconciliation{{StatementDate: recAt, At: recAt}}
			}
			if recSav {
				sav.Reconciliations = []domain.Reconciliation{{StatementDate: recAt, At: recAt}}
			}
			_ = app.PutAccount(chk)
			_ = app.PutAccount(sav)
			_ = app.PutTransaction(domain.Transaction{
				ID: "t-out", AccountID: "chk", TransferAccountID: "sav", TransferGroupID: "tg",
				Date: utcDay(2026, time.April, 10), Payee: "Transfer", Desc: "Transfer", Amount: money.New(-100_00, "USD"),
				Cleared: true, ClearedAt: utcDay(2026, time.April, 10),
			})
			_ = app.PutTransaction(domain.Transaction{
				ID: "t-in", AccountID: "sav", TransferAccountID: "chk", TransferGroupID: "tg",
				Date: utcDay(2026, time.April, 10), Payee: "Transfer", Desc: "Transfer", Amount: money.New(100_00, "USD"),
				Cleared: true, ClearedAt: utcDay(2026, time.April, 10),
			})

			det, err := host.Transactions.Transaction(ctx, "t-out")
			if err != nil {
				t.Fatal(err)
			}
			unclear := false
			chg := transactions.Change{Transactions: []transactions.Ref{det.Ref}, Cleared: &unclear}
			prev, err := host.Transactions.PreviewChange(ctx, chg)
			if err != nil {
				t.Fatal(err)
			}
			wantMatched := 0
			if recChk {
				wantMatched++
			}
			if recSav {
				wantMatched++
			}
			if prev.Matched != wantMatched {
				t.Fatalf("trial %d (recChk=%v recSav=%v): PreviewChange.Matched=%d, want %d", trial, recChk, recSav, prev.Matched, wantMatched)
			}
			before := dumpNonHistoryTables(t, ctx, app)
			rec, err := host.Transactions.Change(ctx, chg)
			if err != nil {
				t.Fatal(err)
			}
			tOut, _ := app.TransactionByID("t-out")
			tIn, _ := app.TransactionByID("t-in")
			if tOut.Cleared || tIn.Cleared {
				t.Fatalf("trial %d transfer legs still cleared: out=%v in=%v", trial, tOut.Cleared, tIn.Cleared)
			}
			assertUndoRedoAndReload(t, ctx, app, host, fmt.Sprintf("bulk transfer trial %d", trial), before, rec)
		}
	})

	t.Run("all_overdrawn_allocation_forecast_and_missing_rate_coming_after", func(t *testing.T) {
		app, host := emptyHost(t)
		now := time.Date(2026, time.December, 27, 12, 0, 0, 0, time.UTC)
		app.SetClock(func() time.Time { return now })
		_ = app.PutAccount(domain.Account{
			ID: "chk", Name: "Checking", Class: domain.ClassAsset, Type: domain.TypeChecking,
			Currency: "USD", OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared,
			OpeningBalance: money.New(-350_00, "USD"),
		})
		plan, err := host.Allocation.Plan(ctx, allocation.Ask{})
		if err != nil {
			t.Fatal(err)
		}
		home, err := host.Dashboard.Page(ctx, dashboard.View{Tiles: map[string]widgetcfg.Config{dashboard.TileForecast: nil}})
		if err != nil {
			t.Fatal(err)
		}
		if plan.Short == nil || plan.Short.Amount.Amount != 350_00 {
			t.Fatalf("Allocation.Plan.Short = %+v, want 35000", plan.Short)
		}
		if home.Tiles.Forecast == nil || home.Tiles.Forecast.Accounts != 1 || home.Tiles.Forecast.Today.Amount.Amount != -350_00 {
			t.Fatalf("Home Forecast = %+v, want Accounts=1 Today=-35000", home.Tiles.Forecast)
		}

		// Coming-after warning must still appear when Spendable.Left has a missing rate (99025f1eb).
		app2, host2 := emptyHost(t)
		app2.SetClock(func() time.Time { return now })
		s2 := app2.Settings()
		s2.BaseCurrency = "USD"
		_ = app2.PutSettings(s2)
		_ = app2.PutAccount(domain.Account{ID: "chk", Name: "Checking", Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "USD", OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared, OpeningBalance: money.New(2000_00, "USD")})
		_ = app2.PutRecurring(domain.Recurring{ID: "pay", Label: "Paycheck", AccountID: "chk", Amount: money.New(1500_00, "USD"), Cadence: domain.CadenceMonthly, NextDue: utcDay(2026, time.December, 30)})
		_ = app2.PutRecurring(domain.Recurring{ID: "rent", Label: "Rent", AccountID: "chk", Amount: money.New(-900_00, "USD"), Cadence: domain.CadenceMonthly, NextDue: utcDay(2027, time.January, 1)})
		_ = app2.PutRecurring(domain.Recurring{ID: "eur", Label: "Euro Bill", Amount: money.New(-3000_00, "EUR"), Cadence: domain.CadenceMonthly, NextDue: utcDay(2026, time.December, 29)})
		h2, err := host2.Dashboard.Page(ctx, dashboard.View{})
		if err != nil {
			t.Fatal(err)
		}
		if h2.Spendable.Left.Complete() || h2.Spendable.After == nil || h2.Spendable.After.First.Name != "Rent" {
			t.Fatalf("missing-rate Left suppressed coming-after warning: Left=%+v After=%+v", h2.Spendable.Left, h2.Spendable.After)
		}
	})

	t.Run("transactions_details_and_form_isolate_shared_cache", func(t *testing.T) {
		app, host := emptyHost(t)
		now := time.Date(2026, time.April, 15, 12, 0, 0, 0, time.UTC)
		app.SetClock(func() time.Time { return now })
		_ = app.PutAccount(domain.Account{ID: "chk", Name: "Checking", Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "USD", OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared})
		if _, err := host.Kernel.Do(ctx, kernel.Command{Name: "test.cf", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
			return kernel.Put(tx, kernel.CustomFields, customfields.Def{
				ID: "cf-trip", EntityType: "transaction", Key: "trip", Label: "Trip",
				Type: customfields.TypeSelect, Options: []string{"Work", "Home"},
			})
		}}); err != nil {
			t.Fatal(err)
		}
		_ = app.PutTransaction(domain.Transaction{
			ID: "tx1", AccountID: "chk", Payee: "Cafe", Desc: "Cafe", Date: utcDay(2026, time.April, 10),
			Amount: money.New(-15_00, "USD"), Custom: map[string]any{"trip": "Work"},
		})
		d1, err := host.Transactions.Transaction(ctx, "tx1")
		if err != nil {
			t.Fatal(err)
		}
		d1.Fields[0].Options[0] = "MUTATED"
		d1.Custom["trip"] = "MUTATED"
		f1, err := host.Transactions.Form(ctx, "tx1", transactions.Seed{})
		if err != nil {
			t.Fatal(err)
		}
		f1.Fields[0].Options[1] = "MUTATED_FORM"
		d2, err := host.Transactions.Transaction(ctx, "tx1")
		if err != nil {
			t.Fatal(err)
		}
		if d2.Fields[0].Options[0] != "Work" || d2.Fields[0].Options[1] != "Home" || d2.Custom["trip"] != "Work" {
			t.Fatalf("Transactions cache polluted: Options=%v Custom=%v", d2.Fields[0].Options, d2.Custom)
		}
	})

	t.Run("reports_edit_tax_max_minor_and_next_bill_day_month_ends", func(t *testing.T) {
		app, host := emptyHost(t)
		now := time.Date(2026, time.January, 31, 12, 0, 0, 0, time.UTC)
		app.SetClock(func() time.Time { return now })
		_ = app.PutAccount(domain.Account{ID: "chk", Name: "Checking", Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "USD", OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared})
		_ = app.PutTransaction(domain.Transaction{ID: "t-jan31", AccountID: "chk", Payee: "Rent", Desc: "Rent", Date: utcDay(2026, time.January, 31), Amount: money.New(-1000_00, "USD")})

		det, err := host.Transactions.Transaction(ctx, "t-jan31")
		if err != nil {
			t.Fatal(err)
		}
		wantNext := utcDay(2026, time.February, 28)
		if !det.NextBillDay.Equal(wantNext) {
			t.Fatalf("NextBillDay(2026-01-31, today=2026-01-31) = %s, want %s", det.NextBillDay.Format(time.DateOnly), wantNext.Format(time.DateOnly))
		}
		// Leap year 2024: Jan 31 -> Feb 29.
		app.SetClock(func() time.Time { return time.Date(2024, time.January, 31, 12, 0, 0, 0, time.UTC) })
		_ = app.PutTransaction(domain.Transaction{ID: "t-leap", AccountID: "chk", Payee: "Rent", Desc: "Rent", Date: utcDay(2024, time.January, 31), Amount: money.New(-1000_00, "USD")})
		detLeap, err := host.Transactions.Transaction(ctx, "t-leap")
		if err != nil {
			t.Fatal(err)
		}
		if !detLeap.NextBillDay.Equal(utcDay(2024, time.February, 29)) {
			t.Fatalf("NextBillDay leap = %s, want 2024-02-29", detLeap.NextBillDay.Format(time.DateOnly))
		}

		// Reports.EditTax refuses above MaxMinor and leaves store untouched.
		app.SetClock(func() time.Time { return time.Date(2026, time.April, 15, 12, 0, 0, 0, time.UTC) })
		s := app.Settings()
		s.BaseCurrency = "USD"
		if err := app.PutSettings(s); err != nil {
			t.Fatal(err)
		}
		taxPage, err := host.Reports.Tax(ctx, 2026)
		if err != nil {
			t.Fatal(err)
		}
		before := dumpNonHistoryTables(t, ctx, app)
		rate22 := 2200
		tooBig := money.New(money.MaxMinor+1, "USD")
		if _, err := host.Reports.EditTax(ctx, kreports.TaxEdit{TaxDraft: kreports.TaxDraft{Year: 2026, Rate: &rate22, LastTax: &tooBig}, Stamp: taxPage.Stamp}); err == nil {
			t.Fatal("EditTax accepted LastTax > MaxMinor")
		}
		assertTablesEqual(t, "EditTax refused", before, dumpNonHistoryTables(t, ctx, app))
		// Valid MaxMinor succeeds and Undo/Redo cleanly.
		okAmt := money.New(money.MaxMinor, "USD")
		rec, err := host.Reports.EditTax(ctx, kreports.TaxEdit{TaxDraft: kreports.TaxDraft{Year: 2026, Rate: &rate22, LastTax: &okAmt}, Stamp: taxPage.Stamp})
		if err != nil {
			t.Fatalf("EditTax MaxMinor: %v", err)
		}
		assertUndoRedoAndReload(t, ctx, app, host, "EditTax MaxMinor", before, rec)
	})

	t.Run("credit_weak_currency_exact_utilization", func(t *testing.T) {
		for trial := range 15 {
			app, host := emptyHost(t)
			now := time.Date(2026, time.April, 15, 12, 0, 0, 0, time.UTC)
			app.SetClock(func() time.Time { return now })
			s := app.Settings()
			s.BaseCurrency = "USD"
			s.FXRates = currency.Quotes(map[string]float64{"VND": 0.00004})
			_ = app.PutSettings(s)

			limit := int64(rng.IntN(90) + 10) // 10..99 VND (< 0.5 USD cents -> rounds to 0 USD)
			owed := int64(rng.IntN(int(limit)+20) + 1)
			_ = app.PutAccount(domain.Account{
				ID: "c1", Name: "VND Card", Class: domain.ClassLiability, Type: domain.TypeCreditCard,
				Currency: "VND", OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared,
				LiabilitySign:  domain.LiabilityNegativeOwed,
				OpeningBalance: money.New(-owed, "VND"),
				CreditLimit:    money.New(limit, "VND"),
			})
			pg, err := host.Credit.Page(ctx, credit.View{})
			if err != nil {
				t.Fatalf("trial %d Credit.Page: %v", trial, err)
			}
			// Independent exact percentage (matching carduse rules).
			wantPct, err := money.MulDiv(owed, 100, limit, money.RoundHalfAwayFromZero)
			if err != nil {
				t.Fatal(err)
			}
			switch {
			case wantPct == 0 && owed > 0, wantPct == 30 && owed*100 > 30*limit, wantPct == 100 && owed > limit:
				wantPct++
			}
			if pg.Answer.Percent != int(wantPct) {
				t.Fatalf("trial %d (owed=%d limit=%d VND): Percent=%d, want %d", trial, owed, limit, pg.Answer.Percent, wantPct)
			}
		}
	})

}
