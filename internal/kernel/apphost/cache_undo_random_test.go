// SPDX-License-Identifier: MIT

package apphost

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"math/rand/v2"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/appstate"
	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/integrity"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/accounts"
	"github.com/monstercameron/CashFlux/internal/kernel/allocation"
	"github.com/monstercameron/CashFlux/internal/kernel/artifacts"
	"github.com/monstercameron/CashFlux/internal/kernel/assistant"
	"github.com/monstercameron/CashFlux/internal/kernel/budgets"
	"github.com/monstercameron/CashFlux/internal/kernel/categories"
	"github.com/monstercameron/CashFlux/internal/kernel/dashboard"
	"github.com/monstercameron/CashFlux/internal/kernel/debt"
	"github.com/monstercameron/CashFlux/internal/kernel/duplicates"
	"github.com/monstercameron/CashFlux/internal/kernel/household"
	"github.com/monstercameron/CashFlux/internal/kernel/loans"
	"github.com/monstercameron/CashFlux/internal/kernel/networth"
	"github.com/monstercameron/CashFlux/internal/kernel/recurring"
	"github.com/monstercameron/CashFlux/internal/kernel/reports"
	"github.com/monstercameron/CashFlux/internal/kernel/rules"
	"github.com/monstercameron/CashFlux/internal/kernel/studio"
	"github.com/monstercameron/CashFlux/internal/kernel/transactions"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/prefs"
	"github.com/monstercameron/CashFlux/internal/store"
)

// dumpNonHistoryTables returns canonical raw JSON per table for every record table except
// command history and audit log, so Undo and refused commands can be checked byte-for-byte.
func dumpNonHistoryTables(t *testing.T, ctx context.Context, app *appstate.App) map[string][]byte {
	t.Helper()
	out := make(map[string][]byte)
	tables := store.RecordTables()
	slices.Sort(tables)
	for _, table := range tables {
		if table == kernel.History.Table() || table == "audit_log" {
			continue
		}
		rows, _, err := app.Store().ListRecords(ctx, table)
		if err != nil {
			t.Fatalf("ListRecords(%s): %v", table, err)
		}
		var buf bytes.Buffer
		for _, r := range rows {
			buf.WriteString(r.ID)
			buf.WriteByte('=')
			buf.Write(r.Data)
			buf.WriteByte('\n')
		}
		out[table] = buf.Bytes()
	}
	return out
}

func assertTablesEqual(t *testing.T, label string, before, after map[string][]byte) {
	t.Helper()
	for table, want := range before {
		if got := after[table]; !bytes.Equal(want, got) {
			t.Errorf("%s: table %s differs byte-for-byte\nBEFORE:\n%s\nAFTER:\n%s", label, table, string(want), string(got))
		}
	}
	for table, got := range after {
		if _, ok := before[table]; !ok && len(got) > 0 {
			t.Errorf("%s: unexpected table %s appeared:\n%s", label, table, string(got))
		}
	}
}

// cloneColdHost builds a fresh Host on a new in-memory SQLite store imported from srcApp so
// warm cached queries can be compared against a cold kernel on the identical snapshot.
func cloneColdHost(t *testing.T, srcApp *appstate.App, nowFn func() time.Time, activeMember string) (*appstate.App, *Host) {
	t.Helper()
	raw, err := srcApp.ExportJSON()
	if err != nil {
		t.Fatalf("ExportJSON: %v", err)
	}
	coldApp, err := appstate.New(io.Discard, false)
	if err != nil {
		t.Fatalf("appstate.New: %v", err)
	}
	coldApp.SetClock(nowFn)
	if err := coldApp.ImportJSON(raw); err != nil {
		t.Fatalf("ImportJSON: %v", err)
	}
	dev := new(household.Memory)
	if activeMember != "" {
		if err := dev.Choose(activeMember); err != nil {
			t.Fatalf("dev.Choose: %v", err)
		}
	}
	coldHost, err := New(coldApp, Options{Device: dev})
	if err != nil {
		t.Fatalf("apphost.New: %v", err)
	}
	return coldApp, coldHost
}

func assertWarmMatchesCold[T any](t *testing.T, label string, warm T, wErr error, cold T, cErr error) {
	t.Helper()
	if (wErr == nil) != (cErr == nil) || !reflect.DeepEqual(warm, cold) {
		t.Fatalf("%s: warm != cold\nwarm=%+v (%v)\ncold=%+v (%v)", label, warm, wErr, cold, cErr)
	}
}

func seedRandomHousehold(t *testing.T, app *appstate.App, now time.Time, baseCur, missingCur string) {
	t.Helper()
	fxMap := map[string]float64{
		"USD": 1.0,
		"EUR": 1.08,
		"JPY": 0.0067,
		"KWD": 3.25,
		"VND": 0.00004,
	}
	delete(fxMap, missingCur)
	delete(fxMap, baseCur)

	s := app.Settings()
	s.BaseCurrency = baseCur
	s.FXRates = currency.Quotes(fxMap)
	if err := app.PutSettings(s); err != nil {
		t.Fatal(err)
	}
	for _, m := range []domain.Member{
		{ID: "m1", Name: "Alice", Role: domain.RoleOwner},
		{ID: "m2", Name: "Bob", Role: domain.RoleAdmin},
		{ID: "m3", Name: "Charlie", Role: domain.RoleViewer},
	} {
		if err := app.PutMember(m); err != nil {
			t.Fatal(err)
		}
	}
	for _, c := range []domain.Category{
		{ID: "c-food", Name: "Food", Kind: domain.KindExpense, Need: domain.NeedNeed},
		{ID: "c-dining", Name: "Dining", Kind: domain.KindExpense, ParentID: "c-food", Need: domain.NeedWant},
		{ID: "c-housing", Name: "Housing", Kind: domain.KindExpense, Need: domain.NeedNeed},
		{ID: "c-auto", Name: "Auto", Kind: domain.KindExpense, Need: domain.NeedNeed},
		{ID: "c-pay", Name: "Salary", Kind: domain.KindIncome},
	} {
		if err := app.PutCategory(c); err != nil {
			t.Fatal(err)
		}
	}
	aprCard, aprLoan := 19.99, 6.5
	escrow := money.New(150_00, baseCur)
	for _, a := range []domain.Account{
		{ID: "a-chk", Name: "Main Checking", Class: domain.ClassAsset, Type: domain.TypeChecking,
			Currency: baseCur, OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared,
			OpeningBalance: money.New(5000_00, baseCur), BalanceAsOf: now.AddDate(0, 0, -5)},
		{ID: "a-sav", Name: "Foreign Savings", Class: domain.ClassAsset, Type: domain.TypeSavings,
			Currency: "JPY", OwnerID: "m1", Scope: domain.ScopeIndividual,
			OpeningBalance: money.New(250000, "JPY"), BalanceAsOf: now.AddDate(0, 0, -50)},
		{ID: "a-kwd", Name: "Dinar Cash", Class: domain.ClassAsset, Type: domain.TypeCash,
			Currency: "KWD", OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared,
			OpeningBalance: money.New(120_500, "KWD"), BalanceAsOf: now.AddDate(0, 0, -2)},
		{ID: "a-over", Name: "Overdrawn Checking", Class: domain.ClassAsset, Type: domain.TypeChecking,
			Currency: baseCur, OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared,
			OpeningBalance: money.New(-250_00, baseCur), BalanceAsOf: now.AddDate(0, 0, -1)},
		{ID: "a-card", Name: "Rewards Card", Class: domain.ClassLiability, Type: domain.TypeCreditCard,
			Currency: baseCur, OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared,
			OpeningBalance: money.New(-1200_00, baseCur), LiabilitySign: domain.LiabilityNegativeOwed,
			CreditLimit: money.New(5000_00, baseCur), MinPayment: money.New(150_00, baseCur),
			DueDayOfMonth: 15, StatementDay: 20, InterestRateAPR: &aprCard, BalanceAsOf: now.AddDate(0, 0, -20)},
		{ID: "a-loan", Name: "Car Loan", Class: domain.ClassLiability, Type: domain.TypeLoan,
			Currency: baseCur, OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared,
			OpeningBalance: money.New(-12000_00, baseCur), LiabilitySign: domain.LiabilityNegativeOwed,
			MinPayment: money.New(400_00, baseCur), PaymentIncludes: &escrow,
			DueDayOfMonth: 10, OriginationDate: now.AddDate(-1, 0, 0), TermMonths: 48,
			InterestRateAPR: &aprLoan, BalanceAsOf: now.AddDate(0, 0, -10)},
		{ID: "a-arch", Name: "Old Account", Class: domain.ClassAsset, Type: domain.TypeChecking,
			Currency: missingCur, OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared,
			OpeningBalance: money.New(500, missingCur), Archived: true},
		{ID: "a-miss", Name: "Unrated Account", Class: domain.ClassAsset, Type: domain.TypeSavings,
			Currency: missingCur, OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared,
			OpeningBalance: money.New(1000, missingCur)},
	} {
		if err := app.PutAccount(a); err != nil {
			t.Fatal(err)
		}
	}
	monthStart := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, time.UTC)
	for _, b := range []domain.Budget{
		{ID: "b-food", Name: "Food", CategoryID: "c-food", Period: domain.PeriodMonthly,
			Limit: money.New(800_00, baseCur), Scope: domain.ScopeShared, OwnerID: domain.GroupOwnerID,
			Rollover: true, RolloverStart: monthStart},
		{ID: "b-watch", Name: "Watch Auto", CategoryID: "c-auto", Period: domain.PeriodMonthly,
			Limit: money.New(300_00, baseCur), TrackingOnly: true, Scope: domain.ScopeShared, OwnerID: domain.GroupOwnerID},
		{ID: "b-sav", Name: "Save House", CategoryID: "c-housing", Period: domain.PeriodMonthly,
			Direction: domain.DirectionSave, Limit: money.New(500_00, baseCur), Scope: domain.ScopeShared, OwnerID: domain.GroupOwnerID},
		{ID: "b-future", Name: "Future Fun", CategoryID: "c-dining", Period: domain.PeriodMonthly,
			Limit: money.New(200_00, baseCur), EffectiveFrom: monthStart.AddDate(0, 2, 0),
			Scope: domain.ScopeShared, OwnerID: domain.GroupOwnerID},
	} {
		if err := app.PutBudget(b); err != nil {
			t.Fatal(err)
		}
	}
	for _, r := range []domain.Recurring{
		{ID: "r-rent", Label: "Rent", Amount: money.New(-1500_00, baseCur), Cadence: domain.CadenceMonthly,
			NextDue: monthStart, AccountID: "a-chk", CategoryID: "c-housing"},
		{ID: "r-loan", Label: "Car Loan Bill", Amount: money.New(-400_00, baseCur), Cadence: domain.CadenceMonthly,
			NextDue: time.Date(now.Year(), now.Month(), 10, 0, 0, 0, 0, time.UTC), AccountID: "a-chk",
			CategoryID: "c-auto", Autopost: true},
		{ID: "r-pay", Label: "Paycheck", Amount: money.New(3000_00, baseCur), Cadence: domain.CadenceBiweekly,
			NextDue: now.AddDate(0, 0, 5), AccountID: "a-chk", CategoryID: "c-pay"},
	} {
		if err := app.PutRecurring(r); err != nil {
			t.Fatal(err)
		}
	}
	for _, g := range []domain.Goal{
		{ID: "g-trip", Name: "Trip", TargetAmount: money.New(3000_00, baseCur), AccountID: "a-chk",
			TargetDate: now.AddDate(1, 0, 0), FundingOrder: 1, Scope: domain.ScopeShared, OwnerID: domain.GroupOwnerID},
		{ID: "g-jpy", Name: "Tokyo", TargetAmount: money.New(500000, "JPY"), AccountID: "a-sav",
			MonthlyContribution: money.New(25000, "JPY"), FundingOrder: 2, Scope: domain.ScopeShared, OwnerID: domain.GroupOwnerID},
	} {
		if err := app.PutGoal(g); err != nil {
			t.Fatal(err)
		}
	}
}

func compareAllCachedQueries(t *testing.T, ctx context.Context, host *Host, app *appstate.App, nowFn func() time.Time, activeMember, label string) {
	t.Helper()
	now := nowFn()
	_, cold := cloneColdHost(t, app, nowFn, activeMember)

	wSrc, wErr := host.Allocation.Sources(ctx, "")
	cSrc, cErr := cold.Allocation.Sources(ctx, "")
	assertWarmMatchesCold(t, label+" Allocation.Sources", wSrc, wErr, cSrc, cErr)

	wPlan, wErr := host.Allocation.Plan(ctx, allocation.Ask{})
	cPlan, cErr := cold.Allocation.Plan(ctx, allocation.Ask{})
	assertWarmMatchesCold(t, label+" Allocation.Plan", wPlan, wErr, cPlan, cErr)

	wArt, wErr := host.Artifacts.Page(ctx, artifacts.View{})
	cArt, cErr := cold.Artifacts.Page(ctx, artifacts.View{})
	assertWarmMatchesCold(t, label+" Artifacts.Page", wArt, wErr, cArt, cErr)

	wAsst, wErr := host.Assistant.Page(ctx, assistant.View{})
	cAsst, cErr := cold.Assistant.Page(ctx, assistant.View{})
	assertWarmMatchesCold(t, label+" Assistant.Page", wAsst, wErr, cAsst, cErr)

	wCat, wErr := host.Categories.Page(ctx, categories.View{})
	cCat, cErr := cold.Categories.Page(ctx, categories.View{})
	assertWarmMatchesCold(t, label+" Categories.Page", wCat, wErr, cCat, cErr)

	wDF, wErr := host.Debt.Frame(ctx)
	cDF, cErr := cold.Debt.Frame(ctx)
	assertWarmMatchesCold(t, label+" Debt.Frame", wDF, wErr, cDF, cErr)

	wDP, wErr := host.Debt.Page(ctx, debt.View{})
	cDP, cErr := cold.Debt.Page(ctx, debt.View{})
	assertWarmMatchesCold(t, label+" Debt.Page", wDP, wErr, cDP, cErr)

	wDup, wErr := host.Duplicates.Page(ctx, duplicates.View{})
	cDup, cErr := cold.Duplicates.Page(ctx, duplicates.View{})
	assertWarmMatchesCold(t, label+" Duplicates.Page", wDup, wErr, cDup, cErr)

	wH, wErr := host.Health.Page(ctx)
	cH, cErr := cold.Health.Page(ctx)
	assertWarmMatchesCold(t, label+" Health.Page", wH, wErr, cH, cErr)

	recView := recurring.View{From: now.AddDate(0, -1, 0), To: now.AddDate(0, 1, 0)}
	wRP, wErr := host.Recurring.Page(ctx, recView)
	cRP, cErr := cold.Recurring.Page(ctx, recView)
	assertWarmMatchesCold(t, label+" Recurring.Page", wRP, wErr, cRP, cErr)

	wRR, wErr := host.Recurring.Review(ctx)
	cRR, cErr := cold.Recurring.Review(ctx)
	assertWarmMatchesCold(t, label+" Recurring.Review", wRR, wErr, cRR, cErr)

	wTP, wErr := host.Rules.TryPast(ctx, rules.Past{Since: rules.LastTwelveMonths, How: rules.Fill})
	cTP, cErr := cold.Rules.TryPast(ctx, rules.Past{Since: rules.LastTwelveMonths, How: rules.Fill})
	assertWarmMatchesCold(t, label+" Rules.TryPast", wTP, wErr, cTP, cErr)

	wSP, wErr := host.Studio.Page(ctx)
	cSP, cErr := cold.Studio.Page(ctx)
	assertWarmMatchesCold(t, label+" Studio.Page", wSP, wErr, cSP, cErr)

	wSR, wErr := host.Studio.Ready(ctx)
	cSR, cErr := cold.Studio.Ready(ctx)
	assertWarmMatchesCold(t, label+" Studio.Ready", wSR, wErr, cSR, cErr)

	wST, wErr := host.Studio.Tiles(ctx, studio.TilesQuery{})
	cST, cErr := cold.Studio.Tiles(ctx, studio.TilesQuery{})
	assertWarmMatchesCold(t, label+" Studio.Tiles", wST, wErr, cST, cErr)

	wTS, wErr := host.Tasks.Suggestions(ctx)
	cTS, cErr := cold.Tasks.Suggestions(ctx)
	assertWarmMatchesCold(t, label+" Tasks.Suggestions", wTS, wErr, cTS, cErr)

	txView := transactions.View{Time: transactions.Time{Kind: transactions.Month, From: now}}
	wTxP, wErr := host.Transactions.Page(ctx, txView)
	cTxP, cErr := cold.Transactions.Page(ctx, txView)
	assertWarmMatchesCold(t, label+" Transactions.Page", wTxP, wErr, cTxP, cErr)

	wTxC, wErr := host.Transactions.Calendar(ctx, txView)
	cTxC, cErr := cold.Transactions.Calendar(ctx, txView)
	assertWarmMatchesCold(t, label+" Transactions.Calendar", wTxC, wErr, cTxC, cErr)

	if len(wTxP.IDs) > 0 {
		txID := wTxP.IDs[0]
		wDet, wErr := host.Transactions.Transaction(ctx, txID)
		cDet, cErr := cold.Transactions.Transaction(ctx, txID)
		assertWarmMatchesCold(t, label+" Transactions.Transaction("+txID+")", wDet, wErr, cDet, cErr)
	}

	wAnsB, wErr := host.Assistant.Answer(ctx, "how are my budgets")
	cAnsB, cErr := cold.Assistant.Answer(ctx, "how are my budgets")
	assertWarmMatchesCold(t, label+" Assistant.Answer(budgets)", wAnsB, wErr, cAnsB, cErr)

	wAnsS, wErr := host.Assistant.Answer(ctx, "how much can I spend")
	cAnsS, cErr := cold.Assistant.Answer(ctx, "how much can I spend")
	assertWarmMatchesCold(t, label+" Assistant.Answer(spend)", wAnsS, wErr, cAnsS, cErr)

	// Cross-page invariants: Accounts (Owned - Owed) == NetWorth.Net and Dashboard == Allocation spendable.
	dash, dErr := host.Dashboard.Page(ctx, dashboard.View{})
	acctsPage, aErr := host.Accounts.Page(ctx, accounts.View{})
	nwPage, nwErr := host.NetWorth.Page(ctx, networth.View{})
	if dErr == nil && aErr == nil && nwErr == nil &&
		acctsPage.Opening.Owned.Complete() && acctsPage.Opening.Owed.Complete() && nwPage.Net.Complete() {
		if acctNet, err := acctsPage.Opening.Owned.Amount.Sub(acctsPage.Opening.Owed.Amount); err == nil && acctNet != nwPage.Net.Amount {
			t.Errorf("%s: NetWorth mismatch Accounts(Owned-Owed)=%+v vs NetWorth=%+v", label, acctNet, nwPage.Net.Amount)
		}
	}
	if dErr == nil {
		wantSpend := dash.Spendable.Left.Amount
		if wantSpend.IsNegative() {
			wantSpend = money.Zero(wantSpend.Currency)
		}
		if wPlan.Spendable != wantSpend {
			t.Errorf("%s: SafeToSpend mismatch Dashboard=%+v (clamped %+v) vs Allocation=%+v", label, dash.Spendable.Left.Amount, wantSpend, wPlan.Spendable)
		}
	}
	_, _ = host.Budgets.Page(ctx, budgets.View{})
	_, _ = host.Reports.Page(ctx, reports.View{})
}

// TestCachedVsFreshAndUndoRandom drives 5 multi-currency households across 250 random steps
// (fixed seed) on real SQLite stores, verifying that:
//   - every kernel.Cached query matches a fresh cold Host on the exact same snapshot (across
//     commits, failed commands, Undo, day advances, same-day timezone shifts, actor/role switches,
//     FX/preference/keep/alias updates, and direct outside store writes),
//   - every failed command leaves every non-history table byte-for-byte untouched,
//   - every Undo restores every non-history table byte-for-byte,
//   - cross-page NetWorth / SafeToSpend parity and integrity.Run hold throughout.
func TestCachedVsFreshAndUndoRandom(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	rng := rand.New(rand.NewPCG(20261227, 777001))

	zones := []*time.Location{
		time.UTC,
		time.FixedZone("UTC-5", -5*3600),
		time.FixedZone("UTC+9", 9*3600),
		time.FixedZone("", -5*3600),
		time.FixedZone("", +5*3600),
	}
	startDates := []time.Time{
		time.Date(2024, time.February, 29, 22, 30, 0, 0, zones[1]), // leap day, late evening west of UTC
		time.Date(2026, time.January, 31, 23, 15, 0, 0, zones[1]),  // Jan 31 month-end
		time.Date(2026, time.March, 31, 1, 15, 0, 0, zones[2]),     // Mar 31 early morning east of UTC
		time.Date(2026, time.April, 30, 12, 0, 0, 0, zones[0]),     // Apr 30 month-end
		time.Date(2026, time.December, 31, 22, 0, 0, 0, zones[1]),  // Dec 31 year-end
	}
	currencies := []string{"USD", "EUR", "JPY", "KWD", "VND"}

	for trial, start := range startDates {
		now := start
		nowFn := func() time.Time { return now }

		app, err := appstate.New(io.Discard, false)
		if err != nil {
			t.Fatal(err)
		}
		app.SetClock(nowFn)
		dev := new(household.Memory)
		host, err := New(app, Options{Device: dev})
		if err != nil {
			t.Fatal(err)
		}

		baseCur := currencies[trial%4]
		missingCur := currencies[(trial+2)%len(currencies)]
		if missingCur == baseCur {
			missingCur = "VND"
		}
		seedRandomHousehold(t, app, now, baseCur, missingCur)
		activeMember := "m1"
		if err := dev.Choose(activeMember); err != nil {
			t.Fatal(err)
		}

		compareAllCachedQueries(t, ctx, host, app, nowFn, activeMember, fmt.Sprintf("trial-%d-initial", trial))

		txSeq := 0
		for step := range 50 {
			op := rng.IntN(16)
			label := fmt.Sprintf("trial-%d-step-%d-op-%d", trial, step, op)
			beforeBytes := dumpNonHistoryTables(t, ctx, app)
			var receipt kernel.Receipt
			var cmdErr error
			doUndo := rng.IntN(2) == 0

			switch op {
			case 0: // Add transaction (expense / income / future / multi-currency)
				txSeq++
				acctID := []string{"a-chk", "a-sav", "a-kwd", "a-card", "a-miss"}[rng.IntN(5)]
				cur := baseCur
				switch acctID {
				case "a-sav":
					cur = "JPY"
				case "a-kwd":
					cur = "KWD"
				case "a-miss":
					cur = missingCur
				}
				amt := money.New(rng.Int64N(50000)+100, cur)
				comesIn := rng.IntN(4) == 0
				catID := []string{"c-food", "c-dining", "c-housing", "c-auto"}[rng.IntN(4)]
				if comesIn {
					catID = "c-pay"
				}
				receipt, cmdErr = host.Transactions.Add(ctx, transactions.Draft{
					ID:         fmt.Sprintf("tx-%d-%d", trial, txSeq),
					AccountID:  acctID,
					Day:        now.AddDate(0, 0, rng.IntN(45)-35),
					Payee:      []string{"Market", "Cafe", "Gas Station", "Employer", "   "}[rng.IntN(5)],
					Note:       fmt.Sprintf("Random tx %d", txSeq),
					Amount:     &amt,
					ComesIn:    comesIn,
					CategoryID: catID,
				})

			case 1: // Transfer between accounts
				txSeq++
				tr, err := host.Accounts.Transfer(ctx, accounts.Transfer{
					ID:            fmt.Sprintf("tr-%d-%d", trial, txSeq),
					FromAccountID: "a-chk",
					ToAccountID:   []string{"a-card", "a-loan", "a-over"}[rng.IntN(3)],
					Day:           now.AddDate(0, 0, -rng.IntN(20)),
					Amount:        money.New(rng.Int64N(20000)+1000, baseCur),
					Description:   "Transfer",
				})
				receipt, cmdErr = tr.Receipt, err

			case 2: // Raise food budget
				if bPage, err := host.Budgets.Page(ctx, budgets.View{}); err == nil {
					for _, l := range bPage.Budgets {
						if l.ID == "b-food" {
							receipt, cmdErr = host.Budgets.Raise(ctx, budgets.Raise{
								ID: l.ID, Stamp: l.Stamp, Amount: money.New(rng.Int64N(10000)+500, baseCur),
							})
							break
						}
					}
				}

			case 3: // Toggle FX rate for missing currency
				receipt, cmdErr = host.Kernel.Do(ctx, kernel.Command{Name: "test.fx", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
					st, err := kernel.Settings(tx)
					if err != nil {
						return err
					}
					if st.FXRates == nil {
						st.FXRates = map[string]money.Rate{}
					}
					if _, has := st.FXRates[missingCur]; has {
						delete(st.FXRates, missingCur)
					} else {
						q, _ := currency.ParseQuote("1.25")
						st.FXRates[missingCur] = q
					}
					return kernel.PutSettings(tx, st)
				}})

			case 4: // Toggle household preferences
				receipt, cmdErr = host.Kernel.Do(ctx, kernel.Command{Name: "test.prefs", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
					raw, _, err := kernel.Value(tx, kernel.SettingValues, "cashflux:prefs")
					if err != nil {
						return err
					}
					p := prefs.Default()
					if raw != "" {
						_ = json.Unmarshal([]byte(raw), &p)
					}
					if p.WeekStart == "monday" {
						p.WeekStart = "sunday"
					} else {
						p.WeekStart = "monday"
					}
					p.BudgetRolloverLeftover = !p.BudgetRolloverLeftover
					b, _ := json.Marshal(p)
					return kernel.SetValue(tx, kernel.SettingValues, "cashflux:prefs", string(b))
				}})

			case 5: // Update cash buffer to keep
				receipt, cmdErr = host.Kernel.Do(ctx, kernel.Command{Name: "test.keep", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
					return kernel.SetValue(tx, kernel.Values, "cashflux:keep", fmt.Sprintf(`{"amount":%d,"currency":%q}`, rng.Int64N(50000), baseCur))
				}})

			case 6: // Add payee alias
				txSeq++
				receipt, cmdErr = host.Kernel.Do(ctx, kernel.Command{Name: "test.alias", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
					return kernel.Put(tx, kernel.PayeeAliases, domain.PayeeAlias{
						ID: fmt.Sprintf("pa-%d", txSeq), RawPayee: "market", Display: fmt.Sprintf("SuperMarket %d", txSeq),
					})
				}})

			case 7: // Loan rate change ("changed" vs "wrong")
				if f, err := host.Loans.Form(ctx, "a-loan"); err == nil {
					newRate, _ := money.NewRate(int64(400+rng.IntN(600)), 10000)
					kind := loans.RateWasWrong
					if rng.IntN(2) == 0 {
						kind = loans.RateChanged
					}
					receipt, cmdErr = host.Loans.SetTerms(ctx, loans.Edit{
						Stamp: f.Stamp,
						Terms: loans.Terms{
							AccountID: "a-loan", Rate: &newRate, RateKind: kind,
							RateFrom: now.AddDate(0, 0, -rng.IntN(15)),
							Payment:  f.Terms.Payment, Includes: f.Terms.Includes,
						},
					})
				}

			case 8: // Add shared cost
				txSeq++
				amt := money.New(4000, baseCur)
				receipt, cmdErr = host.Household.Split(ctx, household.CostDraft{
					ID: fmt.Sprintf("sc-%d-%d", trial, txSeq), What: "Shared dinner", Day: now,
					PayerID: "m1", Amount: &amt, Currency: baseCur, How: household.Equally, SharedBy: []string{"m1", "m2"},
				})

			case 9: // Advance clock day or switch timezone (including unnamed FixedZone)
				doUndo = false
				if rng.IntN(2) == 0 {
					now = now.AddDate(0, 0, rng.IntN(3)+1)
				} else {
					now = now.In(zones[rng.IntN(len(zones))])
				}
				compareAllCachedQueries(t, ctx, host, app, nowFn, activeMember, label+"-clock")
				continue

			case 10: // Switch active member (Owner / Admin / Viewer)
				doUndo = false
				activeMember = []string{"m1", "m2", "m3"}[rng.IntN(3)]
				if err := dev.Choose(activeMember); err != nil {
					t.Fatal(err)
				}
				compareAllCachedQueries(t, ctx, host, app, nowFn, activeMember, label+"-actor-"+activeMember)
				activeMember = "m1"
				if err := dev.Choose(activeMember); err != nil {
					t.Fatal(err)
				}
				continue

			case 11: // Add rule
				txSeq++
				receipt, cmdErr = host.Rules.Add(ctx, rules.Draft{
					ID: fmt.Sprintf("rule-%d-%d", trial, txSeq), Text: "market", Category: "c-food",
				})

			case 12: // Update debt plan
				if dp, err := host.Debt.Page(ctx, debt.View{}); err == nil && dp.Plan != nil {
					receipt, cmdErr = host.Debt.SetPlan(ctx, debt.PlanEdit{
						Stamp: dp.Plan.Edit.Stamp,
						Extra: money.New(rng.Int64N(30000), baseCur),
						By:    []debt.Order{debt.ByRate, debt.ByBalance}[rng.IntN(2)],
					})
				}

			case 13: // Add category
				txSeq++
				receipt, cmdErr = host.Categories.Add(ctx, categories.Draft{
					ID: fmt.Sprintf("cat-%d-%d", trial, txSeq), Name: fmt.Sprintf("Cat %d", txSeq), Kind: categories.Spending,
				})

			case 14: // Add studio tile placement
				txSeq++
				receipt, cmdErr = host.Kernel.Do(ctx, kernel.Command{Name: "test.tile", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
					return kernel.Put(tx, kernel.Placements, domain.Placement{
						ID: fmt.Sprintf("pl-%d-%d", trial, txSeq), Surface: "dashboard",
						Spec: domain.WidgetSpec{Title: fmt.Sprintf("Tile %d", txSeq), Kind: "metric"},
					})
				}})

			case 15: // Direct outside write to Store (simulating sync / background write)
				doUndo = false
				txSeq++
				if err := app.PutTransaction(domain.Transaction{
					ID: fmt.Sprintf("ext-%d-%d", trial, txSeq), AccountID: "a-chk",
					CategoryID: "c-food", Payee: "Outside Shop", Desc: "Outside Shop",
					Date: now.AddDate(0, 0, -rng.IntN(10)), Amount: money.New(-1234, baseCur),
				}); err != nil {
					t.Fatal(err)
				}
				compareAllCachedQueries(t, ctx, host, app, nowFn, activeMember, label+"-outside")
				continue
			}

			if cmdErr != nil {
				assertTablesEqual(t, fmt.Sprintf("%s (refused err=%v)", label, cmdErr), beforeBytes, dumpNonHistoryTables(t, ctx, app))
				continue
			}

			if step%10 == 0 || op == 3 || op == 4 || op == 5 || op == 6 || op == 7 || op == 11 || op == 12 || op == 13 || op == 14 {
				compareAllCachedQueries(t, ctx, host, app, nowFn, activeMember, label+"-after-commit")
			}

			if doUndo && receipt.Changed() {
				if _, uErr := host.Kernel.Undo(ctx, receipt); uErr != nil {
					t.Errorf("%s: Undo failed unexpectedly: %v", label, uErr)
				} else {
					assertTablesEqual(t, label+" (after Undo)", beforeBytes, dumpNonHistoryTables(t, ctx, app))
					if step%10 == 0 || op == 3 || op == 4 || op == 5 || op == 6 || op == 7 {
						compareAllCachedQueries(t, ctx, host, app, nowFn, activeMember, label+"-after-undo")
					}
				}
			}

			if probs := integrity.Run(integrity.Input{
				Accounts:     app.Accounts(),
				Transactions: app.Transactions(),
				Budgets:      app.Budgets(),
				Goals:        app.Goals(),
				Links:        app.TxnLinks(),
				Rates:        app.Settings().RatesIn(app.Settings().BaseCurrency),
				Today:        host.Kernel.Today(),
			}); len(probs) > 0 {
				t.Errorf("%s: integrity problems: %+v", label, probs)
			}
		}
	}
}
