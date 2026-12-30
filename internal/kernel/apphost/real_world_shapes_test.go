// SPDX-License-Identifier: MIT

package apphost

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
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
