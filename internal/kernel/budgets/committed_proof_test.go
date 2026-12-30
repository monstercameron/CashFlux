// SPDX-License-Identifier: MIT

package budgets_test

import (
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/budgets"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/money"
)

func seedCarPaymentHousehold(t *testing.T, txns []domain.Transaction) (*kerneltest.Fixture, budgets.API) {
	t.Helper()
	f := kerneltest.New(t)
	f.Clock.Set(time.Date(2026, time.December, 26, 12, 0, 0, 0, time.UTC))
	api := budgets.New(f.Kernel)
	kerneltest.Seed(t, f, kernel.Categories,
		domain.Category{ID: "cat-transport", Name: "Transportation", Kind: domain.KindExpense},
		domain.Category{ID: "cat-autoloan", Name: "Auto loans", Kind: domain.KindExpense, ParentID: "cat-transport"},
		domain.Category{ID: "cat-dining", Name: "Dining", Kind: domain.KindExpense},
	)
	kerneltest.Seed(t, f, kernel.Accounts,
		domain.Account{ID: "chk", Name: "Checking", Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "USD", OwnerID: budgets.Shared},
		domain.Account{ID: "sav", Name: "Savings", Class: domain.ClassAsset, Type: domain.TypeSavings, Currency: "USD", OwnerID: budgets.Shared},
		domain.Account{ID: "car-m", Name: "Marcus Car Loan", Class: domain.ClassLiability, Type: domain.TypeLoan, Currency: "USD", OwnerID: budgets.Shared},
		domain.Account{ID: "car-p", Name: "Priya Car Loan", Class: domain.ClassLiability, Type: domain.TypeLoan, Currency: "USD", OwnerID: budgets.Shared},
	)
	kerneltest.Seed(t, f, kernel.Budgets,
		domain.Budget{ID: "bud-transport", Name: "Transportation", Scope: domain.ScopeShared, OwnerID: domain.GroupOwnerID, CategoryID: "cat-transport", Period: domain.PeriodMonthly, Limit: usd(130000)},
		domain.Budget{ID: "bud-dining", Name: "Dining", Scope: domain.ScopeShared, OwnerID: domain.GroupOwnerID, CategoryID: "cat-dining", Period: domain.PeriodMonthly, Limit: usd(30000)},
	)
	kerneltest.Seed(t, f, kernel.Recurring,
		domain.Recurring{ID: "rec-carpay-m", Label: "Car payment (Marcus)", Amount: usd(-62000), Cadence: domain.CadenceMonthly, NextDue: time.Date(2026, time.December, 15, 0, 0, 0, 0, time.UTC), AccountID: "chk", CategoryID: "cat-autoloan", Autopost: true},
		domain.Recurring{ID: "rec-carpay-p", Label: "Car payment (Priya)", Amount: usd(-48000), Cadence: domain.CadenceMonthly, NextDue: time.Date(2026, time.December, 17, 0, 0, 0, 0, time.UTC), AccountID: "chk", CategoryID: "cat-autoloan", Autopost: true},
	)
	if len(txns) > 0 {
		kerneltest.Seed(t, f, kernel.Transactions, txns...)
		billsPaid(t, f)
	}
	return f, api
}

// TestTransferPaidCarBillsCannotBeReMovedByCover verifies the end-to-end kernel
// invariants: paying $1,100 of car bills out of a $1,300 budget by transfer
// clears BillsDue to $0 while keeping Free at $200, preventing Cover and
// CoverOffer from moving the already-paid $1,100 to another budget.
func TestTransferPaidCarBillsCannotBeReMovedByCover(t *testing.T) {
	dec := budgets.View{
		From: time.Date(2026, time.December, 1, 0, 0, 0, 0, time.UTC),
		To:   time.Date(2026, time.December, 31, 0, 0, 0, 0, time.UTC),
	}
	transferTxns := []domain.Transaction{
		{ID: "tx-cm-out", AccountID: "chk", TransferAccountID: "car-m", Date: time.Date(2026, time.December, 15, 0, 0, 0, 0, time.UTC), Desc: "Car payment (Marcus)", Amount: usd(-62000), Source: domain.TxnSourceRecurring},
		{ID: "tx-cm-in", AccountID: "car-m", TransferAccountID: "chk", Date: time.Date(2026, time.December, 15, 0, 0, 0, 0, time.UTC), Desc: "Car payment (Marcus)", Amount: usd(62000), Source: domain.TxnSourceRecurring},
		{ID: "tx-cp-out", AccountID: "chk", TransferAccountID: "car-p", Date: time.Date(2026, time.December, 17, 0, 0, 0, 0, time.UTC), Desc: "Car payment (Priya)", Amount: usd(-48000), Source: domain.TxnSourceRecurring},
		{ID: "tx-cp-in", AccountID: "car-p", TransferAccountID: "chk", Date: time.Date(2026, time.December, 17, 0, 0, 0, 0, time.UTC), Desc: "Car payment (Priya)", Amount: usd(48000), Source: domain.TxnSourceRecurring},
		// Dining overspent by $500 so CoverOffer asks Transportation for $500.
		{ID: "tx-dining", AccountID: "chk", CategoryID: "cat-dining", Date: time.Date(2026, time.December, 20, 0, 0, 0, 0, time.UTC), Desc: "Holiday dinner", Amount: usd(-80000)},
	}
	expenseTxns := []domain.Transaction{
		{ID: "exp-cm", AccountID: "chk", CategoryID: "cat-autoloan", Date: time.Date(2026, time.December, 15, 0, 0, 0, 0, time.UTC), Desc: "Car payment (Marcus)", Amount: usd(-62000)},
		{ID: "exp-cp", AccountID: "chk", CategoryID: "cat-autoloan", Date: time.Date(2026, time.December, 17, 0, 0, 0, 0, time.UTC), Desc: "Car payment (Priya)", Amount: usd(-48000)},
		{ID: "tx-dining", AccountID: "chk", CategoryID: "cat-dining", Date: time.Date(2026, time.December, 20, 0, 0, 0, 0, time.UTC), Desc: "Holiday dinner", Amount: usd(-80000)},
	}

	_, txAPI := seedCarPaymentHousehold(t, transferTxns)
	_, expAPI := seedCarPaymentHousehold(t, expenseTxns)

	txPage, err := txAPI.Page(t.Context(), dec)
	if err != nil {
		t.Fatal(err)
	}
	expPage, err := expAPI.Page(t.Context(), dec)
	if err != nil {
		t.Fatal(err)
	}
	findLine := func(p budgets.Page, id string) budgets.Line {
		for _, l := range p.Budgets {
			if l.ID == id {
				return l
			}
		}
		t.Fatalf("budget %q not found on page", id)
		return budgets.Line{}
	}
	txTransport := findLine(txPage, "bud-transport")
	expTransport := findLine(expPage, "bud-transport")
	if txTransport.BillsDue.Amount != usd(0) || txTransport.Free != usd(20000) || txTransport.Free != expTransport.Free || txTransport.PerDay != expTransport.PerDay {
		t.Fatalf("transfer vs expense line mismatch:\n  transfer: %+v\n  expense:  %+v", txTransport, expTransport)
	}
	if txPage.Opening.Left.Amount != usd(20000) || txPage.Opening.Left.Amount != expPage.Opening.Left.Amount {
		t.Fatalf("Opening.Left mismatch: transfer=%v expense=%v, want $200", txPage.Opening.Left.Amount, expPage.Opening.Left.Amount)
	}

	// CoverOffer must offer at most $200 from Transportation (never $500 / $1,100), matching expense-paid
	// when Transportation is selected as source.
	day := time.Date(2026, time.December, 26, 0, 0, 0, 0, time.UTC)
	txAutoOffer, err := txAPI.CoverOffer(t.Context(), budgets.CoverAsk{Day: day, To: map[string]money.Money{"bud-dining": usd(50000)}})
	if err != nil {
		t.Fatal(err)
	}
	expAutoOffer, err := expAPI.CoverOffer(t.Context(), budgets.CoverAsk{Day: day, To: map[string]money.Money{"bud-dining": usd(50000)}})
	if err != nil {
		t.Fatal(err)
	}
	// 84 percent of Transportation is gone either way, and a nearly used budget is not asked by itself.
	if txAutoOffer.Total.Amount != usd(0) || txAutoOffer.Total.Amount != expAutoOffer.Total.Amount || txAutoOffer.Short.Amount != expAutoOffer.Short.Amount {
		t.Fatalf("auto CoverOffer offered %v (short %v), want what it offers after ordinary payments: %v (short %v)",
			txAutoOffer.Total.Amount, txAutoOffer.Short.Amount, expAutoOffer.Total.Amount, expAutoOffer.Short.Amount)
	}
	askFromTransport := budgets.CoverAsk{Day: day, To: map[string]money.Money{"bud-dining": usd(50000)}, FromIDs: []string{"bud-transport"}}
	txOffer, err := txAPI.CoverOffer(t.Context(), askFromTransport)
	if err != nil {
		t.Fatal(err)
	}
	expOffer, err := expAPI.CoverOffer(t.Context(), askFromTransport)
	if err != nil {
		t.Fatal(err)
	}
	if txOffer.Total.Amount != usd(20000) || txOffer.Short.Amount != usd(30000) {
		t.Fatalf("CoverOffer offered %v (short %v), want $200 offered / $300 short", txOffer.Total.Amount, txOffer.Short.Amount)
	}
	if txOffer.Total.Amount != expOffer.Total.Amount || txOffer.Short.Amount != expOffer.Short.Amount ||
		len(txOffer.Sources) != 1 || len(expOffer.Sources) != 1 ||
		txOffer.Sources[0].Free != expOffer.Sources[0].Free || txOffer.Sources[0].Kept != expOffer.Sources[0].Kept {
		t.Fatalf("CoverOffer transfer=%+v vs expense=%+v", txOffer, expOffer)
	}

	// Cover MUST reject an attempt to move $500 (or $200.01) out of Transportation.
	diningLine := findLine(txPage, "bud-dining")
	_, err = txAPI.Cover(t.Context(), budgets.Cover{
		Day: day,
		Moves: []budgets.Move{{
			ToID:  "bud-dining",
			Stamp: diningLine.Stamp,
			From:  map[string]money.Money{"bud-transport": usd(50000)},
		}},
	})
	if err == nil {
		t.Fatal("Cover allowed moving $500 when only $200 was free after transfer-paid car bills")
	}

	// Cover allows moving the genuinely free $200.
	if _, err := txAPI.Cover(t.Context(), budgets.Cover{
		Day: day,
		Moves: []budgets.Move{{
			ToID:  "bud-dining",
			Stamp: diningLine.Stamp,
			From:  map[string]money.Money{"bud-transport": usd(20000)},
		}},
	}); err != nil {
		t.Fatalf("Cover rejected moving genuinely free $200: %v", err)
	}
}

// TestSavingsTransferNamedCarDoesNotClearCarPaymentBill verifies that a
// transfer to Savings described only as "Car" does not match and clear
// "Car payment (Marcus)" in the Transportation budget.
func TestSavingsTransferNamedCarDoesNotClearCarPaymentBill(t *testing.T) {
	_, api := seedCarPaymentHousehold(t, []domain.Transaction{
		{ID: "tx-sav-out", AccountID: "chk", TransferAccountID: "sav", Date: time.Date(2026, time.December, 15, 0, 0, 0, 0, time.UTC), Desc: "Car", Amount: usd(-62000)},
		{ID: "tx-sav-in", AccountID: "sav", TransferAccountID: "chk", Date: time.Date(2026, time.December, 15, 0, 0, 0, 0, time.UTC), Desc: "Car", Amount: usd(62000)},
	})
	page, err := api.Page(t.Context(), budgets.View{
		From: time.Date(2026, time.December, 1, 0, 0, 0, 0, time.UTC),
		To:   time.Date(2026, time.December, 31, 0, 0, 0, 0, time.UTC),
	})
	if err != nil {
		t.Fatal(err)
	}
	var transport budgets.Line
	for _, l := range page.Budgets {
		if l.ID == "bud-transport" {
			transport = l
		}
	}
	if transport.BillsDue.Amount != usd(110000) || transport.Free != usd(20000) || len(transport.Bills) != 2 {
		t.Errorf("savings transfer described as 'Car' must not clear Car payment bill: BillsDue=%v Free=%v Bills=%+v",
			transport.BillsDue.Amount, transport.Free, transport.Bills)
	}
}
