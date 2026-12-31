// SPDX-License-Identifier: MIT

package apphost

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/accounts"
	"github.com/monstercameron/CashFlux/internal/kernel/activity"
	"github.com/monstercameron/CashFlux/internal/kernel/budgets"
	"github.com/monstercameron/CashFlux/internal/kernel/categories"
	"github.com/monstercameron/CashFlux/internal/kernel/credit"
	"github.com/monstercameron/CashFlux/internal/kernel/dashboard"
	"github.com/monstercameron/CashFlux/internal/kernel/debt"
	"github.com/monstercameron/CashFlux/internal/kernel/documents"
	"github.com/monstercameron/CashFlux/internal/kernel/duplicates"
	"github.com/monstercameron/CashFlux/internal/kernel/goals"
	"github.com/monstercameron/CashFlux/internal/kernel/household"
	"github.com/monstercameron/CashFlux/internal/kernel/investments"
	"github.com/monstercameron/CashFlux/internal/kernel/loans"
	"github.com/monstercameron/CashFlux/internal/kernel/networth"
	"github.com/monstercameron/CashFlux/internal/kernel/notifications"
	"github.com/monstercameron/CashFlux/internal/kernel/recurring"
	"github.com/monstercameron/CashFlux/internal/kernel/reports"
	"github.com/monstercameron/CashFlux/internal/kernel/rules"
	"github.com/monstercameron/CashFlux/internal/kernel/tasks"
	"github.com/monstercameron/CashFlux/internal/kernel/transactions"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/store"
)

// TestRealWorldTransactionShapesAcrossAllAreas builds a synthetic household modeling complex
// real-world ledger shapes (v1 market/balance adjustments without BalanceCheckpointAt, savings &
// brokerage & loan transfers, credit card refunds, multi-account types, zero-based budgets) and
// verifies that every transaction-touching kernel area agrees and that full JSON/CSV exports succeed.
func TestRealWorldTransactionShapesAcrossAllAreas(t *testing.T) {
	usd := func(minor int64) money.Money { return money.New(minor, "USD") }
	on := func(m time.Month, d int) time.Time { return time.Date(2026, m, d, 0, 0, 0, 0, time.UTC) }

	rawDS := store.Dataset{
		SchemaVersion: 2, // v1 export schema
		Settings:      parityBaseSettings("USD", map[string]float64{"EUR": 1.08}),
		Accounts: []domain.Account{
			{ID: "chk", Name: "Main Checking", Type: domain.TypeChecking, Class: domain.ClassAsset, Currency: "USD", OpeningBalance: usd(5_000_00)},
			{ID: "sav", Name: "Emergency Savings", Type: domain.TypeSavings, Class: domain.ClassAsset, Currency: "USD", OpeningBalance: usd(4_000_00)},
			{ID: "card", Name: "Rewards Card", Type: domain.TypeCreditCard, Class: domain.ClassLiability, LiabilitySign: domain.LiabilityPositiveOwed, Currency: "USD", OpeningBalance: usd(1_200_00), CreditLimit: usd(10_000_00)},
			{ID: "loan", Name: "Auto Loan", Type: domain.TypeLoan, Class: domain.ClassLiability, LiabilitySign: domain.LiabilityPositiveOwed, Currency: "USD", OpeningBalance: usd(12_000_00)},
			{ID: "mort", Name: "Home Mortgage", Type: domain.TypeMortgage, Class: domain.ClassLiability, LiabilitySign: domain.LiabilityPositiveOwed, Currency: "USD", OpeningBalance: usd(180_000_00)},
			{ID: "prop", Name: "Home Property", Type: domain.TypeProperty, Class: domain.ClassAsset, Currency: "USD", OpeningBalance: usd(250_000_00)},
			{ID: "veh", Name: "Family Vehicle", Type: domain.TypeVehicle, Class: domain.ClassAsset, Currency: "USD", OpeningBalance: usd(20_000_00)},
			{ID: "brok", Name: "Brokerage", Type: domain.TypeInvestment, Class: domain.ClassAsset, Currency: "USD", OpeningBalance: usd(18_000_00)},
			{ID: "util", Name: "Electric Utility", Type: domain.TypeUtilities, Class: domain.ClassLiability, LiabilitySign: domain.LiabilityPositiveOwed, Currency: "USD", OpeningBalance: usd(0)},
		},
		Categories: []domain.Category{
			{ID: "cat-pay", Name: "Salary", Kind: domain.KindIncome},
			{ID: "cat-food", Name: "Groceries", Kind: domain.KindExpense},
			{ID: "cat-util", Name: "Electric", Kind: domain.KindExpense},
			{ID: "cat-xfr", Name: "Transfer", Kind: domain.KindExpense},
		},
		Budgets: []domain.Budget{
			{ID: "b-food", Name: "Groceries", CategoryID: "cat-food", Period: domain.PeriodMonthly, Limit: usd(600_00), OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared},
		},
		Goals: []domain.Goal{
			{ID: "g-emg", Name: "Emergency Fund", TargetAmount: usd(15_000_00), CurrentAmount: usd(4_000_00), OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared},
		},
		Transactions: []domain.Transaction{
			// Regular income and spending (including flow-booked scanned credit card purchases/payments + checkpoint).
			{ID: "t-pay-aug", AccountID: "chk", Date: on(time.August, 14), Desc: "Employer Payroll", CategoryID: "cat-pay", Amount: usd(4_000_00)},
			{ID: "t-food-aug", AccountID: "card", Date: on(time.August, 15), Desc: "Corner Market", CategoryID: "cat-food", Amount: usd(-240_00), Source: domain.TxnSourceScanned},
			{ID: "t-ref-aug", AccountID: "card", Date: on(time.August, 16), Desc: "PayPal - Corner Market", CategoryID: "cat-food", Amount: usd(40_00), Source: domain.TxnSourceScanned, MoneyBack: true},
			{ID: "t-card-pay", AccountID: "card", Date: on(time.August, 17), Desc: "Credit card payment", Amount: usd(300_00), Source: domain.TxnSourceScanned, ExcludeFromReports: true},
			{ID: "t-card-chk", AccountID: "card", Date: on(time.August, 18), Desc: "Balance checkpoint", Amount: usd(-200_00), Source: domain.TxnSourceManual, ExcludeFromReports: true, BalanceCheckpointAt: on(time.August, 18)},
			// Legacy v1 market & balance adjustments saved WITHOUT BalanceCheckpointAt.
			{ID: "adj-prop", AccountID: "prop", Date: on(time.August, 17), Desc: "Balance adjustment", Amount: usd(25_000_00), ExcludeFromReports: true, Tags: []string{"account-adjustment", "offset"}},
			{ID: "adj-veh", AccountID: "veh", Date: on(time.August, 17), Desc: "Balance adjustment", Amount: usd(-1_500_00), ExcludeFromReports: true, Tags: []string{"account-adjustment", "offset"}},
			{ID: "adj-brok", AccountID: "brok", Date: on(time.August, 17), Desc: "Balance adjustment", Amount: usd(2_200_00), ExcludeFromReports: true, Tags: []string{"account-adjustment", "offset"}},
			{ID: "adj-mort", AccountID: "mort", Date: on(time.August, 17), Desc: "Balance adjustment", Amount: usd(-3_000_00), ExcludeFromReports: true, Tags: []string{"account-adjustment", "offset"}},
			{ID: "util-bill", AccountID: "util", Date: on(time.August, 5), Desc: "Monthly Electric", CategoryID: "cat-util", Amount: usd(-150_00)},
			{ID: "adj-util", AccountID: "util", Date: on(time.August, 17), Desc: "Balance adjustment", Amount: usd(150_00), ExcludeFromReports: true, Tags: []string{"utility-zero-balance", "offset"}},
			// Unlinked transfers that should be converted in bulk.
			{ID: "mv-sav-1", AccountID: "chk", Date: on(time.August, 20), Desc: "Transfer to savings", CategoryID: "cat-xfr", Amount: usd(-500_00)},
			{ID: "mv-sav-1-in", AccountID: "sav", Date: on(time.August, 20), Desc: "Transfer from checking", CategoryID: "cat-pay", Amount: usd(500_00)},
			{ID: "mv-sav-2", AccountID: "chk", Date: on(time.August, 28), Desc: "Transfer to savings", CategoryID: "cat-xfr", Amount: usd(-300_00)},
			// Imported brokerage market adjustment not yet tagged as a balance adjustment.
			{ID: "brok-raw-adj", AccountID: "brok", Date: on(time.August, 29), Desc: "Quarterly Market Revaluation", CategoryID: "cat-pay", Amount: usd(800_00)},
		},
	}

	rawJSON, err := json.Marshal(rawDS)
	if err != nil {
		t.Fatal(err)
	}
	imported, err := store.Import(rawJSON)
	if err != nil {
		t.Fatalf("store.Import(v1): %v", err)
	}
	now := on(time.August, 31)
	app := loadParityApp(t, imported, now)
	host, err := New(app, Options{})
	if err != nil {
		t.Fatalf("apphost.New: %v", err)
	}
	ctx := t.Context()

	// 0. Run startup debt-sign conversion (just as browser routines do) and verify flow-booked
	// scanned credit card purchases stay negative expenses (never flipped to positive income).
	rep, err := host.Accounts.DebtRepairs(ctx, accounts.DebtQuery{Scope: accounts.OpenDebts})
	if err != nil {
		t.Fatalf("DebtRepairs: %v", err)
	}
	for _, row := range rep.Rows {
		if row.State == accounts.DebtReady {
			exp := row.Full.After
			if _, err := host.Accounts.RepairDebt(ctx, row.AccountID, accounts.DebtRepair{Copy: "test-copy", Expected: &exp}); err != nil {
				t.Fatalf("RepairDebt(%s): %v", row.AccountID, err)
			}
		}
	}
	foodDet, err := host.Transactions.Transaction(ctx, "t-food-aug")
	if err != nil {
		t.Fatalf("Transaction(t-food-aug): %v", err)
	}
	if foodDet.Flow != transactions.Out || foodDet.Amount.Amount != -240_00 {
		t.Fatalf("scanned credit card purchase flipped after debt repair: Flow=%v Amount=%v, want Out -24000", foodDet.Flow, foodDet.Amount)
	}
	refDet, err := host.Transactions.Transaction(ctx, "t-ref-aug")
	if err != nil {
		t.Fatalf("Transaction(t-ref-aug): %v", err)
	}
	if refDet.Payee != "Corner Market" {
		t.Fatalf("PayPal - Corner Market normalized to %q, want %q", refDet.Payee, "Corner Market")
	}

	// 1. Legacy v1 market/balance adjustments must NOT show up as money in or spent on single-account views.
	for _, acctID := range []string{"prop", "veh", "mort"} {
		p, err := host.Transactions.Page(ctx, transactions.View{
			AccountIDs: []string{acctID},
			Time:       transactions.Time{Kind: transactions.AllDays},
		})
		if err != nil {
			t.Fatalf("OneAccount(%s): %v", acctID, err)
		}
		if p.Answer.In.Amount.Amount != 0 || p.Answer.Out.Amount.Amount != 0 {
			t.Fatalf("account %s leaked legacy adjustment into In=%v Out=%v", acctID, p.Answer.In.Amount, p.Answer.Out.Amount)
		}
	}

	// 2. Mark the imported brokerage revaluation as a balance adjustment via SetAdjustment.
	adjRefs, err := host.Transactions.Refs(ctx, []string{"brok-raw-adj"})
	if err != nil || len(adjRefs) != 1 {
		t.Fatalf("Refs(brok-raw-adj): %v %v", adjRefs, err)
	}
	if _, err := host.Transactions.SetAdjustment(ctx, adjRefs[0], true); err != nil {
		t.Fatalf("SetAdjustment(brok-raw-adj): %v", err)
	}
	brokPage, err := host.Transactions.Page(ctx, transactions.View{AccountIDs: []string{"brok"}, Time: transactions.Time{Kind: transactions.AllDays}})
	if err != nil {
		t.Fatalf("OneAccount(brok): %v", err)
	}
	if brokPage.Count != 0 || brokPage.Answer.In.Amount.Amount != 0 || brokPage.Answer.Out.Amount.Amount != 0 {
		t.Fatalf("brokerage after SetAdjustment: Count=%d In=%v Out=%v, want 0/0/0", brokPage.Count, brokPage.Answer.In.Amount, brokPage.Answer.Out.Amount)
	}
	brokBal, err := host.Accounts.Balance(ctx, "brok")
	if err != nil || brokBal.Now.Amount != 21_000_00 {
		t.Fatalf("brokerage balance = %+v err=%v, want 2100000 USD", brokBal, err)
	}

	// 3. Convert both savings transfers in one bulk MakeTransfers call.
	mvRefs, err := host.Transactions.Refs(ctx, []string{"mv-sav-1", "mv-sav-2"})
	if err != nil || len(mvRefs) != 2 {
		t.Fatalf("Refs(mv-sav): %v %v", mvRefs, err)
	}
	if _, err := host.Transactions.MakeTransfers(ctx, []transactions.Pairing{
		{Transaction: mvRefs[0], NewID: "mv-sav-1-unused", AccountID: "sav"},
		{Transaction: mvRefs[1], NewID: "mv-sav-2-in", AccountID: "sav"},
	}); err != nil {
		t.Fatalf("MakeTransfers: %v", err)
	}

	// 4. Mark credit card refund as MoneyBack.
	refRefs, err := host.Transactions.Refs(ctx, []string{"t-ref-aug"})
	if err != nil || len(refRefs) != 1 {
		t.Fatalf("Refs(t-ref-aug): %v %v", refRefs, err)
	}
	if _, err := host.Transactions.SetMoneyBack(ctx, refRefs[0], true); err != nil {
		t.Fatalf("SetMoneyBack: %v", err)
	}

	// 5. Cross-page verification: Transactions == Reports == Budgets == NetWorth == Accounts.
	// Expected August income: $4,000.00 (Salary only; brokerage adjustment, savings transfer, refund all excluded).
	// Expected August spending: $240 - $40 (refund) + $150 (electric) = $350.00.
	txAll, err := host.Transactions.Page(ctx, transactions.View{Time: transactions.Time{Kind: transactions.AllDays}})
	if err != nil {
		t.Fatalf("Transactions.Page(AllDays): %v", err)
	}
	repAll, err := host.Reports.Page(ctx, reports.View{Time: reports.Time{Kind: reports.AllDays}})
	if err != nil {
		t.Fatalf("Reports.Page(AllDays): %v", err)
	}
	if txAll.Answer.In.Amount.Amount != 4_000_00 || txAll.Answer.Spent.Amount.Amount != 350_00 {
		t.Fatalf("Transactions(All) = In:%v Spent:%v, want 400000 / 35000", txAll.Answer.In.Amount, txAll.Answer.Spent.Amount)
	}
	if repAll.In.Amount.Amount != txAll.Answer.In.Amount.Amount || repAll.Out.Amount.Amount != txAll.Answer.Spent.Amount.Amount {
		t.Fatalf("Reports (%v/%v) disagrees with Transactions (%v/%v)", repAll.In.Amount, repAll.Out.Amount, txAll.Answer.In.Amount, txAll.Answer.Spent.Amount)
	}

	acctPage, err := host.Accounts.Page(ctx, accounts.View{})
	if err != nil {
		t.Fatalf("Accounts.Page: %v", err)
	}
	nwPage, err := host.NetWorth.Page(ctx, networth.View{})
	if err != nil {
		t.Fatalf("NetWorth.Page: %v", err)
	}
	wantNet := acctPage.Opening.Owned.Amount.Amount - acctPage.Opening.Owed.Amount.Amount
	if nwPage.Net.Amount.Amount != wantNet {
		t.Fatalf("NetWorth (%d) disagrees with Accounts Owned-Owed (%d)", nwPage.Net.Amount.Amount, wantNet)
	}

	// 6. Exercise every remaining transaction-touching kernel area without error.
	if _, err := host.Dashboard.Page(ctx, dashboard.View{}); err != nil {
		t.Errorf("Dashboard.Page: %v", err)
	}
	if _, err := host.Budgets.Page(ctx, budgets.View{From: on(time.August, 1), To: on(time.August, 31)}); err != nil {
		t.Errorf("Budgets.Page: %v", err)
	}
	if _, err := host.Categories.Page(ctx, categories.View{}); err != nil {
		t.Errorf("Categories.Page: %v", err)
	}
	if _, err := host.Recurring.Page(ctx, recurring.View{}); err != nil {
		t.Errorf("Recurring.Page: %v", err)
	}
	if _, err := host.Debt.Page(ctx, debt.View{}); err != nil {
		t.Errorf("Debt.Page: %v", err)
	}
	if _, err := host.Loans.Page(ctx, loans.View{}); err != nil {
		t.Errorf("Loans.Page: %v", err)
	}
	if _, err := host.Credit.Page(ctx, credit.View{}); err != nil {
		t.Errorf("Credit.Page: %v", err)
	}
	if _, err := host.Goals.Page(ctx, goals.View{}); err != nil {
		t.Errorf("Goals.Page: %v", err)
	}
	if _, err := host.Allocation.Sources(ctx, ""); err != nil {
		t.Errorf("Allocation.Sources: %v", err)
	}
	if _, err := host.Planning.Cash(ctx, 90); err != nil {
		t.Errorf("Planning.Cash: %v", err)
	}
	if _, err := host.Investments.Page(ctx, investments.View{}); err != nil {
		t.Errorf("Investments.Page: %v", err)
	}
	if _, err := host.Duplicates.Page(ctx, duplicates.View{}); err != nil {
		t.Errorf("Duplicates.Page: %v", err)
	}
	if _, err := host.Rules.Page(ctx, rules.View{}); err != nil {
		t.Errorf("Rules.Page: %v", err)
	}
	if _, err := host.Health.Page(ctx); err != nil {
		t.Errorf("Health.Page: %v", err)
	}
	if _, err := host.FixPlan.Page(ctx); err != nil {
		t.Errorf("FixPlan.Page: %v", err)
	}
	if _, err := host.Notifications.Page(ctx, notifications.Lens{}); err != nil {
		t.Errorf("Notifications.Page: %v", err)
	}
	if _, err := host.Documents.Page(ctx, documents.View{}); err != nil {
		t.Errorf("Documents.Page: %v", err)
	}
	if _, err := host.Events.Page(ctx); err != nil {
		t.Errorf("Events.Page: %v", err)
	}
	if _, err := host.Tasks.Page(ctx, tasks.View{}); err != nil {
		t.Errorf("Tasks.Page: %v", err)
	}
	if _, err := host.Household.Page(ctx, household.View{}); err != nil {
		t.Errorf("Household.Page: %v", err)
	}
	if _, err := host.Activity.Page(ctx, activity.View{Limit: 50}); err != nil {
		t.Errorf("Activity.Page: %v", err)
	}
	if _, err := host.Search.Names(ctx); err != nil {
		t.Errorf("Search.Names: %v", err)
	}
	if _, err := host.Studio.Page(ctx); err != nil {
		t.Errorf("Studio.Page: %v", err)
	}
	if _, err := host.Workflows.Page(ctx); err != nil {
		t.Errorf("Workflows.Page: %v", err)
	}

	// 7. Full JSON & All-Data CSV export round-trip check.
	exportedJSON, err := app.ExportJSON()
	if err != nil {
		t.Fatalf("app.ExportJSON: %v", err)
	}
	exportedDS, err := store.Import(exportedJSON)
	if err != nil {
		t.Fatalf("re-import exported JSON: %v", err)
	}
	exportedZIP, err := store.ExportAllCSV(exportedDS)
	if err != nil {
		t.Fatalf("store.ExportAllCSV: %v", err)
	}
	zr, err := zip.NewReader(bytes.NewReader(exportedZIP), int64(len(exportedZIP)))
	if err != nil || len(zr.File) < 20 {
		t.Fatalf("ExportAllCSV zip files=%d err=%v, want >=20", len(zr.File), err)
	}
}

// TestRealWorldCrossPageParityAndCleanup exercises a 100% synthetic household covering checking,
// savings, negative-owed credit card & mortgage, property with two market valuations, vehicle with
// depreciation, brokerage with cash contribution/withdrawal and valuation, linked partial refund,
// standalone MoneyBack, excluded reimbursement, paired transfers, and a 3-item order group.
// It asserts exact hand-computed numeric parity across kernel pages and Undo/Redo round-trips for
// RemoveValuation, KeepStatement/DiscardStatement, and SetAdjustment on an order-group member.
func TestRealWorldCrossPageParityAndCleanup(t *testing.T) {
	usd := func(minor int64) money.Money { return money.New(minor, "USD") }
	on := func(m time.Month, d int) time.Time { return time.Date(2026, m, d, 0, 0, 0, 0, time.UTC) }
	apr := func(v float64) *float64 { return &v }
	opened := on(time.June, 1)
	now := on(time.August, 31)

	ds := store.Dataset{
		SchemaVersion: store.SchemaVersion,
		Settings:      parityBaseSettings("USD", nil),
		Accounts: []domain.Account{
			{ID: "chk", Name: "Main Checking", Type: domain.TypeChecking, Class: domain.ClassAsset, Currency: "USD", OpeningBalance: usd(10_000_00), BalanceAsOf: opened, KnownSince: opened},
			{ID: "sav", Name: "Emergency Savings", Type: domain.TypeSavings, Class: domain.ClassAsset, Currency: "USD", OpeningBalance: usd(20_000_00), BalanceAsOf: opened, KnownSince: opened},
			{ID: "card", Name: "Rewards Card", Type: domain.TypeCreditCard, Class: domain.ClassLiability, LiabilitySign: domain.LiabilityNegativeOwed, Currency: "USD", OpeningBalance: usd(-1_000_00), CreditLimit: usd(10_000_00), InterestRateAPR: apr(20.0), MinPayment: usd(50_00), DueDayOfMonth: 15, BalanceAsOf: opened, KnownSince: opened},
			{ID: "mort", Name: "Home Mortgage", Type: domain.TypeMortgage, Class: domain.ClassLiability, LiabilitySign: domain.LiabilityNegativeOwed, Currency: "USD", OpeningBalance: usd(-200_000_00), InterestRateAPR: apr(4.5), MinPayment: usd(1_200_00), DueDayOfMonth: 1, BalanceAsOf: opened, KnownSince: opened},
			{ID: "prop", Name: "Residence", Type: domain.TypeProperty, Class: domain.ClassAsset, Currency: "USD", OpeningBalance: usd(300_000_00), BalanceAsOf: opened, KnownSince: opened},
			{ID: "veh", Name: "Sedan", Type: domain.TypeVehicle, Class: domain.ClassAsset, Currency: "USD", OpeningBalance: usd(25_000_00), BalanceAsOf: opened, KnownSince: opened},
			{ID: "brok", Name: "Brokerage", Type: domain.TypeInvestment, Class: domain.ClassAsset, Currency: "USD", OpeningBalance: usd(50_000_00), BalanceAsOf: opened, KnownSince: opened},
		},
		Categories: []domain.Category{
			{ID: "cat-pay", Name: "Salary", Kind: domain.KindIncome},
			{ID: "cat-food", Name: "Groceries", Kind: domain.KindExpense},
			{ID: "cat-util", Name: "Utilities", Kind: domain.KindExpense},
			{ID: "cat-shop", Name: "Household Goods", Kind: domain.KindExpense},
		},
		Budgets: []domain.Budget{
			{ID: "b-food", Name: "Groceries", CategoryID: "cat-food", Period: domain.PeriodMonthly, Limit: usd(600_00), OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared},
		},
		Transactions: []domain.Transaction{
			// July 2026 (finished whole month powering Health.Page).
			{ID: "t-jul-pay", AccountID: "chk", Date: on(time.July, 1), Payee: "Employer Payroll", Desc: "July Salary", CategoryID: "cat-pay", Amount: usd(5_000_00)},
			{ID: "t-jul-food", AccountID: "card", Date: on(time.July, 10), Payee: "Corner Market", Desc: "July Groceries", CategoryID: "cat-food", Amount: usd(-400_00)},
			{ID: "t-jul-util", AccountID: "chk", Date: on(time.July, 15), Payee: "City Electric", Desc: "July Utilities", CategoryID: "cat-util", Amount: usd(-200_00)},
			{ID: "t-jul-card-out", AccountID: "chk", Date: on(time.July, 20), Desc: "Card payment", Amount: usd(-400_00), TransferAccountID: "card", TransferGroupID: "xfr-jul-card"},
			{ID: "t-jul-card-in", AccountID: "card", Date: on(time.July, 20), Desc: "Card payment", Amount: usd(400_00), TransferAccountID: "chk", TransferGroupID: "xfr-jul-card"},

			// August 2026 ordinary income & spending.
			{ID: "t-aug-pay", AccountID: "chk", Date: on(time.August, 1), Payee: "Employer Payroll", Desc: "August Salary", CategoryID: "cat-pay", Amount: usd(5_000_00)},
			{ID: "t-aug-food", AccountID: "card", Date: on(time.August, 3), Payee: "Corner Market", Desc: "August Groceries", CategoryID: "cat-food", Amount: usd(-300_00)},
			{ID: "t-aug-util", AccountID: "chk", Date: on(time.August, 4), Payee: "City Electric", Desc: "August Utilities", CategoryID: "cat-util", Amount: usd(-150_00)},

			// Linked partial refund + standalone MoneyBack + excluded reimbursement.
			{ID: "t-aug-food-ref", AccountID: "card", Date: on(time.August, 8), Payee: "Corner Market", Desc: "Partial grocery refund", CategoryID: "cat-food", Amount: usd(50_00)},
			{ID: "t-aug-mb", AccountID: "card", Date: on(time.August, 9), Payee: "Corner Market", Desc: "Store rebate", CategoryID: "cat-food", Amount: usd(20_00), MoneyBack: true},
			{ID: "t-aug-reimb", AccountID: "chk", Date: on(time.August, 11), Payee: "Employer", Desc: "Travel reimbursement", CategoryID: "cat-pay", Amount: usd(250_00), ExcludeFromReports: true},

			// 3-item order group A+B+C ($100 + $60 + $40 = $200).
			{ID: "t-ord-a", AccountID: "card", Date: on(time.August, 12), Payee: "Online Store", Desc: "Order Box A", CategoryID: "cat-shop", Amount: usd(-100_00)},
			{ID: "t-ord-b", AccountID: "card", Date: on(time.August, 13), Payee: "Online Store", Desc: "Order Box B", CategoryID: "cat-shop", Amount: usd(-60_00)},
			{ID: "t-ord-c", AccountID: "card", Date: on(time.August, 14), Payee: "Online Store", Desc: "Order Box C", CategoryID: "cat-shop", Amount: usd(-40_00)},

			// Paired Checking -> Brokerage contribution (+$5,000) & Brokerage -> Checking withdrawal (-$1,000).
			{ID: "t-xfr-brok-in-out", AccountID: "chk", Date: on(time.August, 5), Desc: "Brokerage contribution", Amount: usd(-5_000_00), TransferAccountID: "brok", TransferGroupID: "xfr-aug-brok-in"},
			{ID: "t-xfr-brok-in-in", AccountID: "brok", Date: on(time.August, 5), Desc: "Brokerage contribution", Amount: usd(5_000_00), TransferAccountID: "chk", TransferGroupID: "xfr-aug-brok-in"},
			{ID: "t-xfr-brok-out-out", AccountID: "brok", Date: on(time.August, 10), Desc: "Brokerage withdrawal", Amount: usd(-1_000_00), TransferAccountID: "chk", TransferGroupID: "xfr-aug-brok-out"},
			{ID: "t-xfr-brok-out-in", AccountID: "chk", Date: on(time.August, 10), Desc: "Brokerage withdrawal", Amount: usd(1_000_00), TransferAccountID: "brok", TransferGroupID: "xfr-aug-brok-out"},

			// Paired Checking -> Card & Checking -> Savings transfers.
			{ID: "t-xfr-card-out", AccountID: "chk", Date: on(time.August, 15), Desc: "Card payment", Amount: usd(-700_00), TransferAccountID: "card", TransferGroupID: "xfr-aug-card"},
			{ID: "t-xfr-card-in", AccountID: "card", Date: on(time.August, 15), Desc: "Card payment", Amount: usd(700_00), TransferAccountID: "chk", TransferGroupID: "xfr-aug-card"},
			{ID: "t-xfr-sav-out", AccountID: "chk", Date: on(time.August, 16), Desc: "Savings transfer", Amount: usd(-1_000_00), TransferAccountID: "sav", TransferGroupID: "xfr-aug-sav"},
			{ID: "t-xfr-sav-in", AccountID: "sav", Date: on(time.August, 16), Desc: "Savings transfer", Amount: usd(1_000_00), TransferAccountID: "chk", TransferGroupID: "xfr-aug-sav"},
		},
		TxnLinks: []domain.TxnLink{
			{ID: "lnk-food-ref", Kind: domain.TxnLinkRefundPair, TxnIDs: []string{"t-aug-food", "t-aug-food-ref"}},
			{ID: "grp-order-1", Kind: domain.TxnLinkOrderGroup, TxnIDs: []string{"t-ord-a", "t-ord-b", "t-ord-c"}},
		},
	}

	app := loadParityApp(t, ds, now)
	host, err := New(app, Options{})
	if err != nil {
		t.Fatalf("apphost.New: %v", err)
	}
	ctx := t.Context()

	// Record market valuations through SetBalance (2 on Residence, 1 depreciation on Sedan, 1 on Brokerage).
	if _, err := host.Accounts.SetBalance(ctx, "prop", accounts.BalanceUpdate{
		EntryID:     "val-prop-jul",
		Target:      usd(310_000_00),
		Day:         on(time.July, 15),
		Description: "Zillow",
	}); err != nil {
		t.Fatalf("SetBalance(prop, jul): %v", err)
	}
	propBeforeSecond, err := host.Accounts.Details(ctx, "prop", 0)
	if err != nil {
		t.Fatalf("Details(prop) before second valuation: %v", err)
	}
	stalePropStamp := propBeforeSecond.Form.Stamp

	if _, err := host.Accounts.SetBalance(ctx, "prop", accounts.BalanceUpdate{
		EntryID:     "val-prop-aug",
		Target:      usd(315_000_00),
		Day:         on(time.August, 20),
		Description: "Appraisal",
	}); err != nil {
		t.Fatalf("SetBalance(prop, aug): %v", err)
	}
	if _, err := host.Accounts.SetBalance(ctx, "veh", accounts.BalanceUpdate{
		EntryID:     "val-veh-aug",
		Target:      usd(22_000_00),
		Day:         on(time.August, 18),
		Description: "KBB",
	}); err != nil {
		t.Fatalf("SetBalance(veh, aug): %v", err)
	}
	if _, err := host.Accounts.SetBalance(ctx, "brok", accounts.BalanceUpdate{
		EntryID:     "val-brok-aug",
		Target:      usd(56_000_00),
		Day:         on(time.August, 20),
		Description: "Broker Statement",
	}); err != nil {
		t.Fatalf("SetBalance(brok, aug): %v", err)
	}

	// Hand-computed expectations as of 2026-08-31:
	//   chk  = 10000 + 5000 - 200 - 400 + 5000 - 150 + 250 - 5000 + 1000 - 700 - 1000 = $13,800.00
	//   sav  = 20000 + 1000                                                            = $21,000.00
	//   card = -(1000 + 400 - 400 + 300 - 50 - 20 + 100 + 60 + 40 - 700)               = -$730.00 (owes $730.00)
	//   mort = -$200,000.00 (owes $200,000.00)
	//   prop = $315,000.00  |  veh = $22,000.00  |  brok = $56,000.00
	//   Cash = $34,800.00   |  Cards = $730.00
	//   Owned = 13800 + 21000 + 56000 + 315000 + 22000                                 = $427,800.00
	//   Owed  = 730 + 200000                                                           = $200,730.00
	//   Net   = 427800 - 200730                                                        = $227,070.00
	//   Income (All) = 5000 + 5000                                                     = $10,000.00
	//   Spent  (All) = (400 + 300 - 50 - 20) + (200 + 150) + (100 + 60 + 40)           = $1,180.00
	//   Net/Kept     = 10000 - 1180                                                    = $8,820.00
	//   Moved  (All) = 400 + 700 + 1000 + 5000 + 1000                                  = $8,100.00
	const (
		wantChk   int64 = 13_800_00
		wantSav   int64 = 21_000_00
		wantCash  int64 = wantChk + wantSav // 34,800.00
		wantCards int64 = 730_00
		wantMort  int64 = 200_000_00
		wantProp  int64 = 315_000_00
		wantVeh   int64 = 22_000_00
		wantBrok  int64 = 56_000_00
		wantOwned int64 = wantCash + wantBrok + wantProp + wantVeh // 427,800.00
		wantOwed  int64 = wantCards + wantMort                     // 200,730.00
		wantNet   int64 = wantOwned - wantOwed                     // 227,070.00

		wantIn       int64 = 10_000_00
		wantFood     int64 = 630_00
		wantUtil     int64 = 350_00
		wantShop     int64 = 200_00
		wantSpent    int64 = wantFood + wantUtil + wantShop // 1,180.00
		wantMoved    int64 = 8_100_00
		wantOrderMid int64 = 60_00
	)

	// 1. Accounts.Page == NetWorth.Page.
	acctPage, err := host.Accounts.Page(ctx, accounts.View{})
	if err != nil {
		t.Fatalf("Accounts.Page: %v", err)
	}
	nwPage, err := host.NetWorth.Page(ctx, networth.View{})
	if err != nil {
		t.Fatalf("NetWorth.Page: %v", err)
	}
	if acctPage.Opening.Owned.Amount != usd(wantOwned) || acctPage.Opening.Owed.Amount != usd(wantOwed) ||
		acctPage.Opening.Cash.Amount != usd(wantCash) || acctPage.Opening.Cards.Amount != usd(wantCards) {
		t.Fatalf("Accounts.Page = owned:%v owed:%v cash:%v cards:%v, want %v / %v / %v / %v",
			acctPage.Opening.Owned.Amount, acctPage.Opening.Owed.Amount, acctPage.Opening.Cash.Amount, acctPage.Opening.Cards.Amount,
			usd(wantOwned), usd(wantOwed), usd(wantCash), usd(wantCards))
	}
	if nwPage.Own.Total.Amount != acctPage.Opening.Owned.Amount ||
		nwPage.Owe.Total.Amount != acctPage.Opening.Owed.Amount ||
		nwPage.Net.Amount != usd(wantNet) ||
		nwPage.Reserve.Cash != acctPage.Opening.Cash.Amount {
		t.Fatalf("NetWorth.Page = own:%v owe:%v net:%v cash:%v, want %v / %v / %v / %v",
			nwPage.Own.Total.Amount, nwPage.Owe.Total.Amount, nwPage.Net.Amount, nwPage.Reserve.Cash,
			usd(wantOwned), usd(wantOwed), usd(wantNet), usd(wantCash))
	}

	// 2. Transactions.Page == Reports.Page.
	assertTxAndReportsParity := func(label string, wantSpentNow int64) {
		t.Helper()
		wantKeptNow := wantIn - wantSpentNow
		txPage, err := host.Transactions.Page(ctx, transactions.View{Time: transactions.Time{Kind: transactions.AllDays}})
		if err != nil {
			t.Fatalf("%s Transactions.Page: %v", label, err)
		}
		repPage, err := host.Reports.Page(ctx, reports.View{Time: reports.Time{Kind: reports.AllDays}})
		if err != nil {
			t.Fatalf("%s Reports.Page: %v", label, err)
		}
		if txPage.Answer.Spent.Amount != usd(wantSpentNow) ||
			txPage.Answer.In.Amount != usd(wantIn) ||
			txPage.Answer.Net == nil || *txPage.Answer.Net != usd(wantKeptNow) ||
			txPage.Answer.Moved.Amount != usd(wantMoved) {
			t.Fatalf("%s Transactions.Page = spent:%v in:%v net:%v moved:%v, want %v / %v / %v / %v",
				label, txPage.Answer.Spent.Amount, txPage.Answer.In.Amount, txPage.Answer.Net, txPage.Answer.Moved.Amount,
				usd(wantSpentNow), usd(wantIn), usd(wantKeptNow), usd(wantMoved))
		}
		if repPage.Out.Amount != txPage.Answer.Spent.Amount ||
			repPage.In.Amount != txPage.Answer.In.Amount ||
			repPage.Kept != *txPage.Answer.Net {
			t.Fatalf("%s Reports.Page = out:%v in:%v kept:%v, disagrees with Transactions %v / %v / %v",
				label, repPage.Out.Amount, repPage.In.Amount, repPage.Kept,
				txPage.Answer.Spent.Amount, txPage.Answer.In.Amount, *txPage.Answer.Net)
		}
	}
	assertTxAndReportsParity("initial", wantSpent)

	// 3. Accounts.Details valuations & transfer-adjusted brokerage market gain.
	propDet, err := host.Accounts.Details(ctx, "prop", 0)
	if err != nil {
		t.Fatalf("Details(prop): %v", err)
	}
	if !propDet.Valued || len(propDet.Valuations) != 3 {
		t.Fatalf("Residence Valued=%v len(Valuations)=%d, want true / 3", propDet.Valued, len(propDet.Valuations))
	}
	if propDet.Valuations[0].Value != usd(315_000_00) || propDet.Valuations[0].Change != usd(5_000_00) || propDet.Valuations[0].Source != "Appraisal" ||
		propDet.Valuations[1].Value != usd(310_000_00) || propDet.Valuations[1].Change != usd(10_000_00) || propDet.Valuations[1].Source != "Zillow" ||
		!propDet.Valuations[2].Starting || propDet.Valuations[2].Value != usd(300_000_00) {
		t.Fatalf("Residence Valuations unexpected: %+v", propDet.Valuations)
	}
	if propDet.TotalGain == nil || *propDet.TotalGain != usd(15_000_00) || propDet.TotalGainBPS == nil || *propDet.TotalGainBPS != 500 {
		t.Fatalf("Residence TotalGain=%v BPS=%v, want 1500000 / 500", propDet.TotalGain, propDet.TotalGainBPS)
	}

	vehDet, err := host.Accounts.Details(ctx, "veh", 0)
	if err != nil {
		t.Fatalf("Details(veh): %v", err)
	}
	if !vehDet.Valued || len(vehDet.Valuations) != 2 ||
		vehDet.Valuations[0].Value != usd(wantVeh) || vehDet.Valuations[0].Change != usd(-3_000_00) ||
		vehDet.TotalGain == nil || *vehDet.TotalGain != usd(-3_000_00) ||
		vehDet.TotalGainBPS == nil || *vehDet.TotalGainBPS != -1200 {
		t.Fatalf("Sedan valuations unexpected: TotalGain=%v BPS=%v rows=%+v", vehDet.TotalGain, vehDet.TotalGainBPS, vehDet.Valuations)
	}

	brokDet, err := host.Accounts.Details(ctx, "brok", 0)
	if err != nil {
		t.Fatalf("Details(brok): %v", err)
	}
	// Brokerage raw delta is +$6,000 ($56k - $50k), net cash transfer in is +$4,000 ($5k - $1k),
	// so transfer-adjusted market gain must be exactly +$2,000 (+400 bps).
	if !brokDet.Valued || len(brokDet.Valuations) != 2 ||
		brokDet.Valuations[0].Value != usd(wantBrok) || brokDet.Valuations[0].Change != usd(2_000_00) ||
		brokDet.Valuations[0].ChangeBPS == nil || *brokDet.Valuations[0].ChangeBPS != 400 ||
		brokDet.TotalGain == nil || *brokDet.TotalGain != usd(2_000_00) ||
		brokDet.TotalGainBPS == nil || *brokDet.TotalGainBPS != 400 {
		t.Fatalf("Brokerage transfer-adjusted gain unexpected: TotalGain=%v BPS=%v rows=%+v", brokDet.TotalGain, brokDet.TotalGainBPS, brokDet.Valuations)
	}

	// 4. Categories.Page, Investments.Page, Debt.Page, Health.Page parity.
	catPage, err := host.Categories.Page(ctx, categories.View{})
	if err != nil {
		t.Fatalf("Categories.Page: %v", err)
	}
	if catPage.Income.Total.Amount != usd(wantIn) || catPage.Spending.Total.Amount != usd(wantSpent) {
		t.Fatalf("Categories.Page = income:%v spending:%v, want %v / %v",
			catPage.Income.Total.Amount, catPage.Spending.Total.Amount, usd(wantIn), usd(wantSpent))
	}
	catTotals := map[string]money.Money{}
	for _, c := range catPage.Spending.Categories {
		catTotals[c.ID] = c.Total.Amount
	}
	if catTotals["cat-food"] != usd(wantFood) || catTotals["cat-util"] != usd(wantUtil) || catTotals["cat-shop"] != usd(wantShop) {
		t.Fatalf("Categories spending breakdown = %+v, want food:%v util:%v shop:%v",
			catTotals, usd(wantFood), usd(wantUtil), usd(wantShop))
	}

	invPage, err := host.Investments.Page(ctx, investments.View{})
	if err != nil {
		t.Fatalf("Investments.Page: %v", err)
	}
	if invPage.Total.Amount != usd(wantBrok) || invPage.Opening.Worth.Amount != usd(wantBrok) || len(invPage.Accounts) != 1 {
		t.Fatalf("Investments.Page = total:%v worth:%v accounts:%d, want %v / %v / 1",
			invPage.Total.Amount, invPage.Opening.Worth.Amount, len(invPage.Accounts), usd(wantBrok), usd(wantBrok))
	}

	debtPage, err := host.Debt.Page(ctx, debt.View{})
	if err != nil {
		t.Fatalf("Debt.Page: %v", err)
	}
	if debtPage.Planned.Total.Amount != usd(wantCards) || debtPage.Outside.Total.Amount != usd(wantMort) ||
		debtPage.Planned.Total.Amount.Amount+debtPage.Outside.Total.Amount.Amount != wantOwed {
		t.Fatalf("Debt.Page = planned:%v outside:%v, want %v / %v",
			debtPage.Planned.Total.Amount, debtPage.Outside.Total.Amount, usd(wantCards), usd(wantMort))
	}

	healthPage, err := host.Health.Page(ctx)
	if err != nil {
		t.Fatalf("Health.Page: %v", err)
	}
	if healthPage.Score == nil || len(healthPage.Months) != 1 ||
		healthPage.Months[0].In != usd(5_000_00) || healthPage.Months[0].Out != usd(600_00) || healthPage.Months[0].Kept != usd(4_400_00) {
		t.Fatalf("Health.Page Months/Score unexpected: score=%+v months=%+v", healthPage.Score, healthPage.Months)
	}
	if healthPage.Reserve == nil || healthPage.Reserve.Cash != usd(wantCash) || healthPage.Reserve.Month != usd(600_00) {
		t.Fatalf("Health.Page Reserve = %+v, want cash:%v month:%v", healthPage.Reserve, usd(wantCash), usd(600_00))
	}
	// health rounds card utilization percentage to a whole percent (730 / 10000 = 7.3% -> 7% = 700).
	if healthPage.Cards == nil || healthPage.Cards.Owed != usd(wantCards) || healthPage.Cards.Limits != usd(10_000_00) || healthPage.Cards.Percent != 700 {
		t.Fatalf("Health.Page Cards = %+v, want owed:%v limits:%v pct:700", healthPage.Cards, usd(wantCards), usd(10_000_00))
	}
	if healthPage.Payments == nil || healthPage.Payments.Month != usd(1_250_00) || healthPage.Payments.Income != usd(5_000_00) || healthPage.Payments.Percent != 2500 {
		t.Fatalf("Health.Page Payments = %+v, want month:%v income:%v pct:2500", healthPage.Payments, usd(1_250_00), usd(5_000_00))
	}

	// 5. Cleanup op 1: RemoveValuation (stale stamp -> ErrConflict, fresh stamp -> OK) + Undo/Redo.
	julVal := propDet.Valuations[1]
	if _, err := host.Accounts.RemoveValuation(ctx, "prop", julVal.Day, stalePropStamp); !errors.Is(err, kernel.ErrConflict) {
		t.Fatalf("RemoveValuation with stale stamp err=%v, want kernel.ErrConflict", err)
	}
	rmValRec, err := host.Accounts.RemoveValuation(ctx, "prop", julVal.Day, julVal.Stamp)
	if err != nil {
		t.Fatalf("RemoveValuation(prop, jul): %v", err)
	}
	afterRmVal, err := host.Accounts.Details(ctx, "prop", 0)
	if err != nil {
		t.Fatalf("Details(prop) after RemoveValuation: %v", err)
	}
	if len(afterRmVal.Valuations) != 2 ||
		afterRmVal.Valuations[0].Value != usd(wantProp) || afterRmVal.Valuations[0].Change != usd(15_000_00) ||
		afterRmVal.TotalGain == nil || *afterRmVal.TotalGain != usd(15_000_00) {
		t.Fatalf("Residence after RemoveValuation unexpected: %+v gain=%v", afterRmVal.Valuations, afterRmVal.TotalGain)
	}
	undoRmVal, err := host.Kernel.Undo(ctx, rmValRec)
	if err != nil {
		t.Fatalf("Undo RemoveValuation: %v", err)
	}
	restoredProp, err := host.Accounts.Details(ctx, "prop", 0)
	if err != nil {
		t.Fatalf("Details(prop) after Undo: %v", err)
	}
	if len(restoredProp.Valuations) != 3 || restoredProp.Valuations[0].Change != usd(5_000_00) || restoredProp.Valuations[1].Change != usd(10_000_00) {
		t.Fatalf("Residence after Undo RemoveValuation unexpected: %+v", restoredProp.Valuations)
	}
	redoRmVal, err := host.Kernel.Undo(ctx, undoRmVal)
	if err != nil {
		t.Fatalf("Redo RemoveValuation: %v", err)
	}
	afterRedoRmVal, err := host.Accounts.Details(ctx, "prop", 0)
	if err != nil || len(afterRedoRmVal.Valuations) != 2 {
		t.Fatalf("Residence after Redo RemoveValuation len=%d err=%v, want 2", len(afterRedoRmVal.Valuations), err)
	}
	if _, err := host.Kernel.Undo(ctx, redoRmVal); err != nil {
		t.Fatalf("Restore RemoveValuation: %v", err)
	}

	// 6. Cleanup op 2: KeepStatement -> DiscardStatement (warning gone, ledger untouched) + Undo/Redo.
	hasUnfinished := func(concerns []accounts.Concern) bool {
		for _, c := range concerns {
			if c.Kind == accounts.Unfinished {
				return true
			}
		}
		return false
	}
	chkBeforeStmt, err := host.Accounts.Details(ctx, "chk", 0)
	if err != nil {
		t.Fatalf("Details(chk) before KeepStatement: %v", err)
	}
	if hasUnfinished(chkBeforeStmt.Concerns) {
		t.Fatalf("Checking unexpectedly has unfinished statement before KeepStatement: %+v", chkBeforeStmt.Concerns)
	}
	txBeforeStmt, err := host.Transactions.Page(ctx, transactions.View{AccountIDs: []string{"chk"}, Time: transactions.Time{Kind: transactions.AllDays}})
	if err != nil {
		t.Fatalf("Transactions.Page(chk) before KeepStatement: %v", err)
	}
	stmtBal := usd(wantChk)
	if _, err := host.Accounts.KeepStatement(ctx, "chk", accounts.Statement{Day: on(time.August, 25), Balance: &stmtBal}); err != nil {
		t.Fatalf("KeepStatement(chk): %v", err)
	}
	chkWithStmt, err := host.Accounts.Details(ctx, "chk", 0)
	if err != nil || !hasUnfinished(chkWithStmt.Concerns) {
		t.Fatalf("Checking after KeepStatement concerns=%+v err=%v, want Unfinished", chkWithStmt.Concerns, err)
	}
	discardRec, err := host.Accounts.DiscardStatement(ctx, "chk")
	if err != nil {
		t.Fatalf("DiscardStatement(chk): %v", err)
	}
	chkAfterDiscard, err := host.Accounts.Details(ctx, "chk", 0)
	if err != nil {
		t.Fatalf("Details(chk) after DiscardStatement: %v", err)
	}
	txAfterDiscard, err := host.Transactions.Page(ctx, transactions.View{AccountIDs: []string{"chk"}, Time: transactions.Time{Kind: transactions.AllDays}})
	if err != nil {
		t.Fatalf("Transactions.Page(chk) after DiscardStatement: %v", err)
	}
	if hasUnfinished(chkAfterDiscard.Concerns) {
		t.Fatalf("Checking still has Unfinished concern after DiscardStatement: %+v", chkAfterDiscard.Concerns)
	}
	if chkAfterDiscard.Amount == nil || *chkAfterDiscard.Amount != usd(wantChk) || txAfterDiscard.Count != txBeforeStmt.Count {
		t.Fatalf("DiscardStatement altered ledger: bal=%v count=%d, want %v / %d",
			chkAfterDiscard.Amount, txAfterDiscard.Count, usd(wantChk), txBeforeStmt.Count)
	}
	undoDiscard, err := host.Kernel.Undo(ctx, discardRec)
	if err != nil {
		t.Fatalf("Undo DiscardStatement: %v", err)
	}
	chkUndoDiscard, err := host.Accounts.Details(ctx, "chk", 0)
	if err != nil || !hasUnfinished(chkUndoDiscard.Concerns) {
		t.Fatalf("Checking after Undo DiscardStatement concerns=%+v err=%v, want Unfinished", chkUndoDiscard.Concerns, err)
	}
	if _, err := host.Kernel.Undo(ctx, undoDiscard); err != nil {
		t.Fatalf("Redo DiscardStatement: %v", err)
	}
	chkRedoDiscard, err := host.Accounts.Details(ctx, "chk", 0)
	if err != nil || hasUnfinished(chkRedoDiscard.Concerns) {
		t.Fatalf("Checking after Redo DiscardStatement concerns=%+v err=%v, want no Unfinished", chkRedoDiscard.Concerns, err)
	}

	// 7. Cleanup op 3: SetAdjustment(true) on 1 member of 3-item order group + Undo/Redo.
	inOrderGroup := func(txID string) bool {
		det, err := host.Transactions.Transaction(ctx, txID)
		if err != nil {
			t.Fatalf("Transaction(%s): %v", txID, err)
		}
		for _, b := range det.Belongs {
			if b.Kind == transactions.LinkOrder && b.RecordID == "grp-order-1" {
				return true
			}
		}
		return false
	}
	for _, id := range []string{"t-ord-a", "t-ord-b", "t-ord-c"} {
		if !inOrderGroup(id) {
			t.Fatalf("expected %s to belong to grp-order-1 initially", id)
		}
	}
	ordRefs, err := host.Transactions.Refs(ctx, []string{"t-ord-b"})
	if err != nil || len(ordRefs) != 1 {
		t.Fatalf("Refs(t-ord-b): %v %v", ordRefs, err)
	}
	adjRec, err := host.Transactions.SetAdjustment(ctx, ordRefs[0], true)
	if err != nil {
		t.Fatalf("SetAdjustment(t-ord-b, true): %v", err)
	}
	if inOrderGroup("t-ord-b") {
		t.Fatalf("expected t-ord-b to leave grp-order-1 after SetAdjustment(true)")
	}
	if !inOrderGroup("t-ord-a") || !inOrderGroup("t-ord-c") {
		t.Fatalf("expected remaining order-group members t-ord-a and t-ord-c to stay grouped")
	}
	assertTxAndReportsParity("after SetAdjustment(t-ord-b)", wantSpent-wantOrderMid)
	cardBalAfterAdj, err := host.Accounts.Balance(ctx, "card")
	if err != nil || cardBalAfterAdj.Now != usd(-wantCards) {
		t.Fatalf("card balance after SetAdjustment = %+v err=%v, want %v", cardBalAfterAdj, err, usd(-wantCards))
	}

	undoAdj, err := host.Kernel.Undo(ctx, adjRec)
	if err != nil {
		t.Fatalf("Undo SetAdjustment: %v", err)
	}
	for _, id := range []string{"t-ord-a", "t-ord-b", "t-ord-c"} {
		if !inOrderGroup(id) {
			t.Fatalf("expected %s back in grp-order-1 after Undo SetAdjustment", id)
		}
	}
	assertTxAndReportsParity("after Undo SetAdjustment", wantSpent)

	redoAdj, err := host.Kernel.Undo(ctx, undoAdj)
	if err != nil {
		t.Fatalf("Redo SetAdjustment: %v", err)
	}
	if inOrderGroup("t-ord-b") || !inOrderGroup("t-ord-a") || !inOrderGroup("t-ord-c") {
		t.Fatalf("order group after Redo SetAdjustment unexpected: a=%v b=%v c=%v",
			inOrderGroup("t-ord-a"), inOrderGroup("t-ord-b"), inOrderGroup("t-ord-c"))
	}
	assertTxAndReportsParity("after Redo SetAdjustment", wantSpent-wantOrderMid)

	if _, err := host.Kernel.Undo(ctx, redoAdj); err != nil {
		t.Fatalf("Final Undo SetAdjustment: %v", err)
	}
	assertTxAndReportsParity("after final Undo SetAdjustment", wantSpent)
}
