// SPDX-License-Identifier: MIT

package apphost

import (
	"fmt"
	"math/rand/v2"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/bills"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/accounts"
	"github.com/monstercameron/CashFlux/internal/kernel/loans"
	"github.com/monstercameron/CashFlux/internal/kernel/planning"
	"github.com/monstercameron/CashFlux/internal/kernel/recurring"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/repay"
	"github.com/monstercameron/CashFlux/internal/retirement"
)

// TestBillsPaymentsAndRepayRandom checks 500 random monthly debt schedules (due days 1..31, leap
// years, statement days, 0/2/3-decimal currencies) for payment conservation and no double-Done
// overlap, 100 random Book.Missing trials for confirmed-month extra payments, and byte-for-byte
// Undo of Recurring.Move and Recurring.Pay.
func TestBillsPaymentsAndRepayRandom(t *testing.T) {
	rng := rand.New(rand.NewPCG(20261227, 2002))

	for trial := range 500 {
		year := []int{2024, 2025, 2026, 2028}[rng.IntN(4)]
		dueDay := rng.IntN(31) + 1
		stmtDay := 0
		if rng.IntN(2) == 0 {
			stmtDay = rng.IntN(31) + 1
		}
		minPay := int64(0)
		if rng.IntN(5) != 0 {
			minPay = (rng.Int64N(50) + 1) * 1000
		}
		cur := []string{"USD", "JPY", "KWD"}[rng.IntN(3)]
		acct := domain.Account{
			ID: "debt1", Name: "Debt", Class: domain.ClassLiability, Type: domain.TypeCreditCard,
			Currency: cur, LiabilitySign: domain.LiabilityNegativeOwed,
			OpeningBalance: money.New(-10_000_000, cur),
			MinPayment:     money.New(minPay, cur),
			DueDayOfMonth:  dueDay,
			StatementDay:   stmtDay,
		}
		startDay := time.Date(year, time.January, 1, 0, 0, 0, 0, time.UTC)
		today := startDay.AddDate(0, 8, 0)
		rows := []domain.Transaction{
			{ID: "init", AccountID: "debt1", Date: startDay, Amount: money.New(-50_000, cur)},
		}
		var totalPay int64
		nPays := rng.IntN(14)
		for i := range nPays {
			payDay := startDay.AddDate(0, 0, rng.IntN(220)+1)
			amt := (rng.Int64N(3) + 1) * max(minPay/2, 500)
			totalPay += amt
			rows = append(rows, domain.Transaction{
				ID: fmt.Sprintf("p%d", i), AccountID: "debt1", TransferAccountID: "chk",
				Date: payDay, Amount: money.New(amt, cur),
			})
		}
		marked := map[time.Time]bool{}
		for m := range 8 {
			if rng.IntN(6) == 0 {
				d := bills.NextDue(dueDay, time.Date(year, time.Month(m+1), 1, 0, 0, 0, 0, time.UTC))
				marked[d] = true
			}
		}
		stated := int64(-10_000_000) - 50_000 + totalPay
		p, err := repay.NewPayments(acct, rows, nil, stated, true, today, func(due time.Time) (bool, error) {
			return marked[dateutil.CalendarDayUTC(due)], nil
		})
		if err != nil {
			t.Fatalf("trial %d: NewPayments: %v", trial, err)
		}

		// Payment inflows are never double-counted across due dates and Done matches paid >= minPay.
		var sumAssigned int64
		d := bills.NextDue(dueDay, startDay.AddDate(0, -1, 0))
		end := today.AddDate(0, 3, 0)
		for !d.After(end) {
			given, err := p.PaidFor(d)
			if err != nil {
				t.Fatalf("trial %d PaidFor(%v): %v", trial, d, err)
			}
			got := given.Amount
			if got < 0 {
				t.Fatalf("trial %d PaidFor(%v) negative: %d", trial, d, got)
			}
			sumAssigned += got
			done, err := p.Done(d)
			if err != nil {
				t.Fatalf("trial %d Done(%v): %v", trial, d, err)
			}
			if !marked[d] && !(stated >= 0 && !d.Before(today)) {
				wantDone := got > 0 && got >= minPay
				if done != wantDone {
					t.Fatalf("trial %d due %v: Done=%v != wantDone=%v (paid=%d min=%d)", trial, d, done, wantDone, got, minPay)
				}
			}
			d = bills.NextDue(dueDay, d.AddDate(0, 0, 1))
		}
		if sumAssigned > totalPay {
			t.Fatalf("trial %d (year=%d dueDay=%d stmtDay=%d min=%d): sum(PaidFor)=%d > totalPay=%d",
				trial, year, dueDay, stmtDay, minPay, sumAssigned, totalPay)
		}

		// A single payment smaller than 2*minPay never marks two due dates Done.
		if minPay > 0 && nPays == 1 && len(marked) == 0 {
			doneCount := 0
			d2 := bills.NextDue(dueDay, startDay)
			for !d2.After(today) {
				if ok, _ := p.Done(d2); ok {
					doneCount++
				}
				d2 = bills.NextDue(dueDay, d2.AddDate(0, 0, 1))
			}
			if totalPay < 2*minPay && doneCount > 1 {
				t.Fatalf("trial %d: totalPay=%d < 2*minPay=%d yet %d due dates marked Done",
					trial, totalPay, 2*minPay, doneCount)
			}
		}
	}

	// Extra payments in an already-confirmed month never report unbooked interest.
	for trial := range 100 {
		apr := float64(rng.IntN(150)+10) / 10.0
		acct := domain.Account{
			ID: "loan1", Name: "Loan", Class: domain.ClassLiability, Type: domain.TypeLoan,
			Currency: "USD", LiabilitySign: domain.LiabilityNegativeOwed,
			OpeningBalance: money.New(-20000_00, "USD"), InterestRateAPR: &apr,
			BalanceAsOf: time.Date(2026, time.May, 15, 0, 0, 0, 0, time.UTC),
		}
		rows := []domain.Transaction{
			{ID: "p1", AccountID: "loan1", TransferAccountID: "chk", Date: time.Date(2026, time.May, 1+rng.IntN(15), 0, 0, 0, 0, time.UTC), Amount: money.New(400_00, "USD")},
			{ID: "p2", AccountID: "loan1", TransferAccountID: "chk", Date: time.Date(2026, time.May, 16+rng.IntN(15), 0, 0, 0, 0, time.UTC), Amount: money.New(200_00, "USD")},
		}
		book := repay.NewBook(acct, rows, time.Date(2026, time.May, 31, 0, 0, 0, 0, time.UTC))
		missing, err := book.Missing(time.Date(2026, time.May, 31, 0, 0, 0, 0, time.UTC))
		if err != nil {
			t.Fatalf("trial %d Book.Missing: %v", trial, err)
		}
		if missing != 0 {
			t.Fatalf("trial %d: Book.Missing=%d for extra payment in already-confirmed month, want 0", trial, missing)
		}
	}

	// Recurring.Move and Recurring.Pay + Undo restore all non-history tables byte-for-byte.
	ctx := t.Context()
	app, host := emptyHost(t)
	today := time.Date(2026, time.March, 10, 12, 0, 0, 0, time.UTC)
	app.SetClock(func() time.Time { return today })
	if err := app.PutAccount(domain.Account{ID: "chk", Name: "Checking", Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "USD", OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared, OpeningBalance: money.New(5000_00, "USD")}); err != nil {
		t.Fatal(err)
	}
	if err := app.PutCategory(domain.Category{ID: "util", Name: "Utilities", Kind: domain.KindExpense}); err != nil {
		t.Fatal(err)
	}
	if err := app.PutRecurring(domain.Recurring{ID: "r1", Label: "Power", Amount: money.New(-120_00, "USD"), Cadence: domain.CadenceMonthly, NextDue: time.Date(2026, time.March, 15, 0, 0, 0, 0, time.UTC), AccountID: "chk", CategoryID: "util"}); err != nil {
		t.Fatal(err)
	}

	beforeMove := dumpNonHistoryTables(t, ctx, app)
	recMove, err := host.Recurring.Move(ctx, "r1", time.Date(2026, time.March, 15, 0, 0, 0, 0, time.UTC), time.Date(2026, time.March, 20, 0, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatalf("Recurring.Move: %v", err)
	}
	if _, err := host.Kernel.Undo(ctx, recMove); err != nil {
		t.Fatalf("Undo Recurring.Move: %v", err)
	}
	assertTablesEqual(t, "Undo Recurring.Move", beforeMove, dumpNonHistoryTables(t, ctx, app))

	beforePay := dumpNonHistoryTables(t, ctx, app)
	paid, err := host.Recurring.Pay(ctx, recurring.Payment{ID: "r1", Due: time.Date(2026, time.March, 15, 0, 0, 0, 0, time.UTC)})
	if err != nil {
		t.Fatalf("Recurring.Pay: %v", err)
	}
	if _, err := host.Kernel.Undo(ctx, paid.Receipt); err != nil {
		t.Fatalf("Undo Recurring.Pay: %v", err)
	}
	assertTablesEqual(t, "Undo Recurring.Pay", beforePay, dumpNonHistoryTables(t, ctx, app))
}

// TestLoansRateHistoryPreviewAndUndoRandom runs 40 random multi-currency (USD/JPY/KWD) loan
// lifecycles through real Loans and Accounts commands, verifying that RateUnchosen is refused
// atomically, PreviewTerms equals SetTerms to the minor unit for both RateWasWrong and
// RateChanged, person-corrected interest survives, and Undo restores every table byte-for-byte.
func TestLoansRateHistoryPreviewAndUndoRandom(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	rng := rand.New(rand.NewPCG(20261227, 3003))

	for trial := range 40 {
		app, host := emptyHost(t)
		cur := []string{"USD", "JPY", "KWD"}[rng.IntN(3)]
		today := time.Date(2026, time.June, 20, 12, 0, 0, 0, time.UTC)
		app.SetClock(func() time.Time { return today })
		s := app.Settings()
		s.BaseCurrency = cur
		if err := app.PutSettings(s); err != nil {
			t.Fatal(err)
		}

		initAPR := float64(30+rng.IntN(120)) / 10.0
		escrow := money.New(rng.Int64N(10000), cur)
		if err := app.PutAccount(domain.Account{
			ID: "chk", Name: "Checking", Class: domain.ClassAsset, Type: domain.TypeChecking,
			Currency: cur, OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared,
			OpeningBalance: money.New(50_000_000, cur),
		}); err != nil {
			t.Fatal(err)
		}
		if err := app.PutAccount(domain.Account{
			ID: "loan", Name: "Auto Loan", Class: domain.ClassLiability, Type: domain.TypeLoan,
			Currency: cur, OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared,
			OpeningBalance:  money.New(-1_000_000, cur),
			LiabilitySign:   domain.LiabilityNegativeOwed,
			MinPayment:      money.New(50_000, cur),
			PaymentIncludes: &escrow,
			DueDayOfMonth:   10,
			OriginationDate: time.Date(2025, time.January, 10, 0, 0, 0, 0, time.UTC),
			TermMonths:      36,
			InterestRateAPR: &initAPR,
		}); err != nil {
			t.Fatal(err)
		}

		for m := time.January; m <= time.April; m++ {
			if _, err := host.Accounts.Transfer(ctx, accounts.Transfer{
				ID: fmt.Sprintf("pay-%d-%d", trial, m), FromAccountID: "chk", ToAccountID: "loan",
				Amount: money.New(50_000, cur), Day: time.Date(2026, m, 10, 0, 0, 0, 0, time.UTC),
				Description: "Loan payment",
			}); err != nil {
				t.Fatalf("trial %d transfer month %v: %v", trial, m, err)
			}
		}

		febCorrected := false
		if rng.IntN(2) == 0 {
			febID := repay.InterestPrefix + "loan-2026-02"
			if _, err := host.Kernel.Do(ctx, kernel.Command{Name: "test.correct", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
				row, ok, err := kernel.Get(tx, kernel.Transactions, febID)
				if err != nil || !ok {
					return err
				}
				row.Amount = money.New(-1234, cur)
				return kernel.Put(tx, kernel.Transactions, row)
			}}); err == nil {
				febCorrected = true
			}
		}

		form, err := host.Loans.Form(ctx, "loan")
		if err != nil {
			t.Fatal(err)
		}
		newBps := int64(100 + rng.IntN(1800))
		if float64(newBps)/100.0 == initAPR {
			newBps += 50
		}
		newRate, _ := money.NewRate(newBps, 10000)

		// RateUnchosen must be refused without mutating the store.
		beforeRefuse := dumpNonHistoryTables(t, ctx, app)
		if _, err := host.Loans.SetTerms(ctx, loans.Edit{
			Stamp: form.Stamp,
			Terms: loans.Terms{
				AccountID: "loan", Rate: &newRate, RateKind: loans.RateUnchosen,
				Payment: form.Terms.Payment, Includes: form.Terms.Includes,
			},
		}); err == nil {
			t.Fatalf("trial %d: Loans.SetTerms accepted RateUnchosen when booked interest exists", trial)
		}
		assertTablesEqual(t, fmt.Sprintf("trial %d RateUnchosen", trial), beforeRefuse, dumpNonHistoryTables(t, ctx, app))

		// PreviewTerms must match SetTerms to the minor unit for both RateWasWrong and RateChanged.
		kind := loans.RateWasWrong
		var rateFrom time.Time
		if rng.IntN(2) == 0 {
			kind = loans.RateChanged
			rateFrom = time.Date(2026, time.Month(2+rng.IntN(4)), []int{1, 10, 15, 28}[rng.IntN(4)], 0, 0, 0, 0, time.UTC)
		}
		newEscrow := money.New(rng.Int64N(10000), cur)
		terms := loans.Terms{
			AccountID: "loan", Rate: &newRate, RateKind: kind, RateFrom: rateFrom,
			Payment: form.Terms.Payment, Includes: &newEscrow,
		}
		preview, err := host.Loans.PreviewTerms(ctx, terms)
		if err != nil {
			t.Fatalf("trial %d PreviewTerms: %v", trial, err)
		}

		beforeDump := dumpNonHistoryTables(t, ctx, app)
		beforeParts := map[string]int64{}
		for _, tx := range app.Transactions() {
			if strings.HasPrefix(tx.ID, repay.InterestPrefix+"loan-") || strings.HasPrefix(tx.ID, repay.IncludedPrefix+"loan-") {
				beforeParts[tx.ID] = tx.Amount.Amount
			}
		}

		receipt, err := host.Loans.SetTerms(ctx, loans.Edit{Stamp: form.Stamp, Terms: terms})
		if err != nil {
			t.Fatalf("trial %d SetTerms: %v", trial, err)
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
			if newAmt := afterParts[id]; newAmt != oldAmt {
				m, ok := strings.CutPrefix(id, repay.InterestPrefix+"loan-")
				if !ok {
					m, _ = strings.CutPrefix(id, repay.IncludedPrefix+"loan-")
				}
				changedMonths[m] = true
				actualDelta += oldAmt - newAmt
			}
		}
		if len(changedMonths) != preview.Months || actualDelta != preview.OwedChange.Amount {
			t.Errorf("trial %d (kind=%s from=%v): preview=(months=%d, delta=%d) != actual=(months=%d, delta=%d)",
				trial, kind, rateFrom.Format(time.DateOnly), preview.Months, preview.OwedChange.Amount, len(changedMonths), actualDelta)
		}
		if febCorrected {
			if got, ok := afterParts[repay.InterestPrefix+"loan-2026-02"]; !ok || got != -1234 {
				t.Errorf("trial %d: person-corrected Feb interest altered: got=%d ok=%v", trial, got, ok)
			}
		}
		if receipt.Changed() {
			if _, err := host.Kernel.Undo(ctx, receipt); err != nil {
				t.Fatalf("trial %d Undo SetTerms: %v", trial, err)
			}
			assertTablesEqual(t, fmt.Sprintf("trial %d Undo SetTerms", trial), beforeDump, dumpNonHistoryTables(t, ctx, app))
		}
	}
}

// TestRetirementNeededAndPlanningRandom verifies 1,000 random BalanceToLast / YearsToLast trials
// (exact depletion threshold to the minor unit) and 50 random Planning.Retirement kernel API
// trials across USD/JPY/KWD.
func TestRetirementNeededAndPlanningRandom(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	rng := rand.New(rand.NewPCG(20261227, 4004))

	for trial := range 1000 {
		retPct := rng.IntN(41) - 15
		infPct := rng.IntN(21) - 5
		a := retirement.Assumptions{ReturnPct: float64(retPct), InflationPct: float64(infPct)}
		annual := rng.Int64N(20_000_000)
		yearsUntil := rng.IntN(45)
		horizon := rng.IntN(40) + 1

		nom, todayVal, ok := retirement.BalanceToLast(annual, yearsUntil, horizon, a)
		if !ok {
			continue
		}
		dd := retirement.RunDrawdown(retirement.Spending{
			BalanceMinor: nom, AnnualMinor: annual, YearsUntil: yearsUntil, HorizonYears: horizon,
		}, a)
		if !dd.Known || dd.Depleted || dd.LastsYears != horizon {
			t.Fatalf("trial %d (ret=%d inf=%d ann=%d u=%d h=%d): nom=%d did not last: %+v",
				trial, retPct, infPct, annual, yearsUntil, horizon, nom, dd)
		}
		if nom > 0 {
			ddShort := retirement.RunDrawdown(retirement.Spending{
				BalanceMinor: nom - 1, AnnualMinor: annual, YearsUntil: yearsUntil, HorizonYears: horizon,
			}, a)
			if !ddShort.Known || !ddShort.Depleted || ddShort.LastsYears >= horizon {
				t.Fatalf("trial %d: nom-1=%d still lasted %d years (horizon=%d)", trial, nom-1, ddShort.LastsYears, horizon)
			}
		}
		if yearsUntil == 0 && nom != todayVal {
			t.Fatalf("trial %d: yearsUntil=0 but nom=%d != today=%d", trial, nom, todayVal)
		}

		if annual > 0 && horizon == 40 {
			fire, fOk := retirement.FIRENumber(annual, retirement.DefaultSWRPct)
			_, egg0, eOk := retirement.BalanceToLast(annual, 0, 40, a)
			if fOk && eOk {
				target := max(fire, egg0)
				start := rng.Int64N(max(target*2, 1000))
				contrib := rng.Int64N(5_000_000)
				if y, reached := retirement.YearsToLast(start, contrib, annual, target, 40, a); reached {
					bal := start
					if y > 0 {
						p := retirement.Project(start, contrib, y, a)
						if !p.Known {
							t.Fatalf("trial %d: YearsToLast=%d but Project unknown", trial, y)
						}
						bal = p.FinalNominalMinor
					}
					ddAt := retirement.RunDrawdown(retirement.Spending{
						BalanceMinor: bal, AnnualMinor: annual, YearsUntil: y, HorizonYears: 40,
					}, a)
					if !ddAt.Known || ddAt.Depleted || ddAt.LastsYears != 40 {
						t.Fatalf("trial %d: stopping at YearsToLast=%d (bal=%d) depleted: %+v", trial, y, bal, ddAt)
					}
				}
			}
		}
	}

	for trial := range 50 {
		app, host := emptyHost(t)
		cur := []string{"USD", "JPY", "KWD"}[rng.IntN(3)]
		today := time.Date(2026, time.June, 15, 12, 0, 0, 0, time.UTC)
		app.SetClock(func() time.Time { return today })
		s := app.Settings()
		s.BaseCurrency = cur
		if err := app.PutSettings(s); err != nil {
			t.Fatal(err)
		}

		saved := rng.Int64N(200_000_000)
		if err := app.PutAccount(domain.Account{
			ID: "ret", Name: "401k", Class: domain.ClassAsset, Type: domain.TypeRetirement,
			Currency: cur, OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared,
			OpeningBalance: money.New(saved, cur),
		}); err != nil {
			t.Fatal(err)
		}
		endYr := today.Year() + rng.IntN(35)
		added := money.New(rng.Int64N(5_000_000), cur)
		spent := money.New(rng.Int64N(10_000_000)+1000, cur)
		retPct := rng.IntN(16) - 3
		infPct := rng.IntN(10)
		retBps, infBps := retPct*100, infPct*100
		got, err := host.Planning.Retirement(ctx, &planning.Assumptions{
			Year: &endYr, Added: &added, Spent: &spent, Return: &retBps, Inflation: &infBps,
		})
		if err != nil || got.Needed == nil {
			continue
		}
		fire, _ := retirement.FIRENumber(spent.Amount, retirement.DefaultSWRPct)
		_, egg0, ok := retirement.BalanceToLast(spent.Amount, 0, 40, retirement.Assumptions{ReturnPct: float64(retPct), InflationPct: float64(infPct)})
		if ok {
			exactNeeded := max(fire, egg0)
			steps, _ := money.MulDiv(exactNeeded, 1, got.Step.Amount, money.RoundHalfAwayFromZero)
			wantRounded := steps * got.Step.Amount
			if got.Needed.Amount != wantRounded {
				t.Errorf("trial %d (ret=%d%% inf=%d%%): Needed=%d != rounded(max(fire=%d, egg0=%d))=%d (step=%d)",
					trial, retPct, infPct, got.Needed.Amount, fire, egg0, wantRounded, got.Step.Amount)
			}
			wantBy := planning.NeededByShare
			if egg0 > fire {
				wantBy = planning.NeededByHorizon
			}
			if got.NeededBy != wantBy {
				t.Errorf("trial %d: NeededBy=%q != want %q", trial, got.NeededBy, wantBy)
			}
		}
		if got.Reach == planning.ReachNow && endYr == today.Year() && got.State == planning.RetirementShort {
			t.Errorf("trial %d: ReachNow contradicts RetirementShort on endYr==today.Year() (LastsYears=%d)", trial, got.LastsYears)
		}
	}
}
