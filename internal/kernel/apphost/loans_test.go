// SPDX-License-Identifier: MIT

package apphost

import (
	"fmt"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/appstate"
	"github.com/monstercameron/CashFlux/internal/counted"
	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/accounts"
	"github.com/monstercameron/CashFlux/internal/kernel/transactions"
	"github.com/monstercameron/CashFlux/internal/money"
)

// The old screens and imports save by themselves. The interest that is estimated for a loan payment
// follows them all the same: it comes with the payment, is spending once, makes way for the interest
// on the lender's statement, and goes with the payment.
func TestTheInterestOfAPaymentFollowsTheOldApp(t *testing.T) {
	app := upkeepApp(t)
	apr := 7.4
	if err := app.PutAccount(domain.Account{ID: "car", Name: "Car loan", Currency: "USD", Class: domain.ClassLiability, Type: domain.TypeLoan,
		OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared, OpeningBalance: money.New(-16200_00, "USD"), InterestRateAPR: &apr,
		MinPayment: money.New(620_00, "USD")}); err != nil {
		t.Fatal(err)
	}
	day := time.Date(2026, 5, 5, 0, 0, 0, 0, time.UTC)
	_, payment, err := app.CreateTransferPair(appstate.TransferParams{FromAccountID: "checking", ToAccountID: "car", AmountMinor: 620_00, Date: day, Desc: "Payment"})
	if err != nil {
		t.Fatal(err)
	}
	estimate := "loan-interest-car-2026-05"
	expect := func(why string, spent int64, want ...string) {
		t.Helper()
		all, sum, others := app.Transactions(), int64(0), []string{}
		counter := counted.New(all, nil, currency.Rates{Base: "USD"})
		for _, row := range all {
			if row.AccountID == "car" && !row.IsTransfer() {
				others = append(others, row.ID)
			}
			entry, err := counter.Count(row)
			if err != nil {
				t.Fatal(err)
			}
			if entry.Kind == counted.Spent {
				sum += entry.Value.Amount
			}
		}
		if len(others) != len(want) || len(want) > 0 && want[0] != "" && others[0] != want[0] {
			t.Errorf("%s: %v on the loan, want %v", why, others, want)
		}
		if sum != spent && sum != -spent {
			t.Errorf("%s: %d is spending, want %d", why, sum, spent)
		}
	}
	// $16,200.00 at 7.4%, for one month.
	expect("a payment", 99_90, estimate)

	csv := fmt.Sprintf("date,desc,amount\n%s,Interest charged,-99.12\n", day.AddDate(0, 0, 2).Format("2006-01-02"))
	if result, err := app.ImportTransactionsCSV([]byte(csv), "car", ""); err != nil || result.Imported != 1 {
		t.Fatalf("%+v, %v", result, err)
	}
	expect("the lender's statement", 99_12, "")
	for _, row := range app.Transactions() {
		if row.ID == estimate {
			t.Errorf("the estimate stands next to the lender's charge")
		}
		if !row.IsTransfer() && strings.HasPrefix(row.Desc, "Interest") {
			if err := app.DeleteTransaction(row.ID); err != nil {
				t.Fatal(err)
			}
		}
	}

	second, _, err := app.CreateTransferPair(appstate.TransferParams{FromAccountID: "checking", ToAccountID: "car", AmountMinor: 620_00, Date: day.AddDate(0, 1, 0), Desc: "Payment"})
	if err != nil {
		t.Fatal(err)
	}
	if err := app.DeleteTransactionWithTransferPair(second); err != nil {
		t.Fatal(err)
	}
	if err := app.DeleteTransactionWithTransferPair(payment); err != nil {
		t.Fatal(err)
	}
	expect("the payments are gone", 0)
}

// Correcting a booked interest entry through the real host must keep the person's amount after the
// commit, keep it when the next payment arrives, and undo back to the exact original records
// (R7-specialist-11-1, -2).
func TestCorrectedInterestSurvivesHostCommitAndUndo(t *testing.T) {
	app := upkeepApp(t)
	app.SetClock(func() time.Time { return time.Date(2026, 6, 20, 12, 0, 0, 0, time.UTC) })
	apr := 7.4
	if err := app.PutAccount(domain.Account{
		ID: "car", Name: "Car loan", Currency: "USD", Class: domain.ClassLiability, Type: domain.TypeLoan,
		OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared, OpeningBalance: money.New(-16200_00, "USD"),
		InterestRateAPR: &apr, MinPayment: money.New(620_00, "USD"), DueDayOfMonth: 5,
	}); err != nil {
		t.Fatal(err)
	}
	if err := app.PutCategory(domain.Category{ID: "interest", Name: "Interest", Kind: domain.KindExpense}); err != nil {
		t.Fatal(err)
	}
	host, err := New(app, Options{})
	if err != nil {
		t.Fatal(err)
	}
	ctx := t.Context()

	snapshot := func() ([]domain.Account, []domain.Transaction) {
		t.Helper()
		accts, err := app.Store().ListAccounts()
		if err != nil {
			t.Fatal(err)
		}
		txns, err := app.Store().ListTransactions()
		if err != nil {
			t.Fatal(err)
		}
		return accts, txns
	}
	beforeAccts, beforeTxns := snapshot()

	mayPay, err := host.Accounts.Transfer(ctx, accounts.Transfer{
		ID: kernel.NewID(), FromAccountID: "checking", ToAccountID: "car",
		Amount: money.New(700_00, "USD"), Day: time.Date(2026, 5, 5, 0, 0, 0, 0, time.UTC), Description: "May payment",
	})
	if err != nil {
		t.Fatal(err)
	}
	const mayID, juneID = "loan-interest-car-2026-05", "loan-interest-car-2026-06"
	getTxn := func(id string) domain.Transaction {
		t.Helper()
		row, ok, err := app.Store().GetTransaction(id)
		if err != nil || !ok {
			t.Fatalf("missing transaction %s: ok=%v err=%v", id, ok, err)
		}
		return row
	}
	if got := getTxn(mayID).Amount; got != money.New(-99_90, "USD") {
		t.Fatalf("booked May interest = %v, want -99.90 USD", got)
	}

	form, err := host.Transactions.Form(ctx, mayID, transactions.Seed{})
	if err != nil {
		t.Fatal(err)
	}
	corrected := money.New(109_90, "USD")
	form.Edit.Amount = &corrected
	form.Edit.CategoryID = "interest"
	editReceipt, err := host.Transactions.Edit(ctx, form.Edit)
	if err != nil {
		t.Fatal(err)
	}
	if got := getTxn(mayID).Amount; got != money.New(-109_90, "USD") {
		t.Fatalf("after Transactions.Edit: May interest = %v, want -109.90 USD", got)
	}

	// Next payment in June starts from what is owed with $109.90: $16,200 - $700 + $109.90 = $15,609.90 -> $96.26.
	junePay, err := host.Accounts.Transfer(ctx, accounts.Transfer{
		ID: kernel.NewID(), FromAccountID: "checking", ToAccountID: "car",
		Amount: money.New(700_00, "USD"), Day: time.Date(2026, 6, 5, 0, 0, 0, 0, time.UTC), Description: "June payment",
	})
	if err != nil {
		t.Fatal(err)
	}
	if got := getTxn(mayID).Amount; got != money.New(-109_90, "USD") {
		t.Fatalf("after June payment: May interest = %v, want -109.90 USD", got)
	}
	if got := getTxn(juneID).Amount; got != money.New(-96_26, "USD") {
		t.Fatalf("June interest = %v, want -96.26 USD", got)
	}

	// Undo everything in reverse order: June payment, May edit, May payment.
	if _, err := host.Kernel.Undo(ctx, junePay.Receipt); err != nil {
		t.Fatalf("undo June payment: %v", err)
	}
	if got := getTxn(mayID).Amount; got != money.New(-109_90, "USD") {
		t.Fatalf("after undoing June payment: May interest = %v, want -109.90 USD", got)
	}
	if _, err := host.Kernel.Undo(ctx, editReceipt); err != nil {
		t.Fatalf("undo May interest edit: %v", err)
	}
	if got := getTxn(mayID).Amount; got != money.New(-99_90, "USD") {
		t.Fatalf("after undoing May edit: May interest = %v, want -99.90 USD", got)
	}
	if _, err := host.Kernel.Undo(ctx, mayPay.Receipt); err != nil {
		t.Fatalf("undo May payment: %v", err)
	}
	afterAccts, afterTxns := snapshot()
	if !reflect.DeepEqual(afterAccts, beforeAccts) {
		t.Errorf("accounts after full undo differ:\ngot:  %+v\nwant: %+v", afterAccts, beforeAccts)
	}
	if !reflect.DeepEqual(afterTxns, beforeTxns) {
		t.Errorf("transactions after full undo differ:\ngot:  %+v\nwant: %+v", afterTxns, beforeTxns)
	}
}
