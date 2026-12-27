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
	"github.com/monstercameron/CashFlux/internal/kernel/loans"
	"github.com/monstercameron/CashFlux/internal/kernel/transactions"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/repay"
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
		counter := counted.NewWithLater(all, nil, currency.Rates{Base: "USD"})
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

// Setting "The rate changed" on a loan that currently has no APR must leave all dates before
// RateFrom without a rate and must not book interest on earlier payments.
func TestLoanNilRateToRateChangedDoesNotBleedBackwards(t *testing.T) {
	ctx := t.Context()
	app, host := emptyHost(t)
	today := time.Date(2026, time.June, 20, 12, 0, 0, 0, time.UTC)
	app.SetClock(func() time.Time { return today })

	initAPR := 5.0
	if err := app.PutAccount(domain.Account{
		ID: "chk", Name: "Checking", Class: domain.ClassAsset, Type: domain.TypeChecking,
		Currency: "USD", OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared,
		OpeningBalance: money.New(100_000_00, "USD"),
	}); err != nil {
		t.Fatal(err)
	}
	if err := app.PutAccount(domain.Account{
		ID: "loan", Name: "Auto Loan", Class: domain.ClassLiability, Type: domain.TypeLoan,
		Currency: "USD", OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared,
		OpeningBalance:  money.New(-10_000_00, "USD"),
		LiabilitySign:   domain.LiabilityNegativeOwed,
		MinPayment:      money.New(300_00, "USD"),
		DueDayOfMonth:   10,
		OriginationDate: time.Date(2025, time.January, 10, 0, 0, 0, 0, time.UTC),
		TermMonths:      48,
		InterestRateAPR: &initAPR,
	}); err != nil {
		t.Fatal(err)
	}
	for _, m := range []time.Month{time.January, time.February, time.March} {
		if _, err := host.Accounts.Transfer(ctx, accounts.Transfer{
			ID: fmt.Sprintf("pay-%d", m), FromAccountID: "chk", ToAccountID: "loan",
			Amount: money.New(300_00, "USD"), Day: time.Date(2026, m, 10, 0, 0, 0, 0, time.UTC),
			Description: "Payment",
		}); err != nil {
			t.Fatal(err)
		}
	}
	// Person corrects Feb interest so it stays on the books when the rate is cleared.
	febID := repay.InterestPrefix + "loan-2026-02"
	if _, err := host.Kernel.Do(ctx, kernel.Command{Name: "test.correct", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
		row, ok, err := kernel.Get(tx, kernel.Transactions, febID)
		if err != nil || !ok {
			return fmt.Errorf("missing %s (%v)", febID, err)
		}
		row.Amount = money.New(-40_00, "USD")
		return kernel.Put(tx, kernel.Transactions, row)
	}}); err != nil {
		t.Fatal(err)
	}
	// Clear rate via Loans.SetTerms(Rate=nil, RateWasWrong): InterestRateAPR becomes nil, Feb ShareByPerson stays.
	f1, err := host.Loans.Form(ctx, "loan")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := host.Loans.SetTerms(ctx, loans.Edit{
		Stamp: f1.Stamp,
		Terms: loans.Terms{AccountID: "loan", Rate: nil, RateKind: loans.RateWasWrong, Payment: f1.Terms.Payment},
	}); err != nil {
		t.Fatalf("clear rate: %v", err)
	}
	aCleared, ok, err := app.Store().GetAccount("loan")
	if err != nil || !ok || aCleared.InterestRateAPR != nil {
		t.Fatalf("expected nil APR after clearing, got %+v (%v)", aCleared.InterestRateAPR, err)
	}

	// Set "The rate changed to 7.0% starting June 1, 2026".
	f2, err := host.Loans.Form(ctx, "loan")
	if err != nil {
		t.Fatal(err)
	}
	rate7, err := money.NewRate(700, 10000)
	if err != nil {
		t.Fatal(err)
	}
	june1 := time.Date(2026, time.June, 1, 0, 0, 0, 0, time.UTC)
	if _, err := host.Loans.SetTerms(ctx, loans.Edit{
		Stamp: f2.Stamp,
		Terms: loans.Terms{
			AccountID: "loan", Rate: &rate7, RateKind: loans.RateChanged, RateFrom: june1,
			Payment: f2.Terms.Payment,
		},
	}); err != nil {
		t.Fatalf("set rate changed from June 1: %v", err)
	}
	aAfter, _, err := app.Store().GetAccount("loan")
	if err != nil {
		t.Fatal(err)
	}
	if aprMar, hasMar := aAfter.RateAPROn(time.Date(2026, time.March, 10, 0, 0, 0, 0, time.UTC)); hasMar {
		t.Errorf("RateAPROn(2026-03-10) = (%.2f, true), want (0, false); RateHistory=%+v", aprMar, aAfter.RateHistory)
	}
	// An April 10 payment (before June 1) must book NO interest.
	if _, err := host.Accounts.Transfer(ctx, accounts.Transfer{
		ID: "pay-apr", FromAccountID: "chk", ToAccountID: "loan",
		Amount: money.New(300_00, "USD"), Day: time.Date(2026, time.April, 10, 0, 0, 0, 0, time.UTC),
		Description: "April payment",
	}); err != nil {
		t.Fatal(err)
	}
	if aprInt, ok := app.TransactionByID(repay.InterestPrefix + "loan-2026-04"); ok {
		t.Errorf("April 10 payment before RateFrom=2026-06-01 booked %v interest", aprInt.Amount)
	}
	// A June 10 payment (on/after June 1) must book 7% interest.
	if _, err := host.Accounts.Transfer(ctx, accounts.Transfer{
		ID: "pay-jun", FromAccountID: "chk", ToAccountID: "loan",
		Amount: money.New(300_00, "USD"), Day: time.Date(2026, time.June, 10, 0, 0, 0, 0, time.UTC),
		Description: "June payment",
	}); err != nil {
		t.Fatal(err)
	}
	junInt, ok := app.TransactionByID(repay.InterestPrefix + "loan-2026-06")
	if !ok || !junInt.Amount.IsNegative() {
		t.Errorf("June 10 payment on/after RateFrom=2026-06-01 booked %v (ok=%v), want negative 7%% interest", junInt.Amount, ok)
	}
}

// When Accounts.Edit changes both APR and Balance together, save confirms the balance as of today
// so prior booked interest is not rewritten; Accounts.PreviewEdit must report the exact same
// months and owed delta that Accounts.Edit actually saves (including when a payment on or after
// today is affected by the new balance checkpoint).
func TestAccountsEditPreviewMatchesSaveWithBalanceUpdate(t *testing.T) {
	ctx := t.Context()
	app, host := emptyHost(t)
	today := time.Date(2026, time.June, 20, 12, 0, 0, 0, time.UTC)
	app.SetClock(func() time.Time { return today })

	initAPR := 5.0
	if err := app.PutAccount(domain.Account{
		ID: "chk", Name: "Checking", Class: domain.ClassAsset, Type: domain.TypeChecking,
		Currency: "USD", OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared,
		OpeningBalance: money.New(100_000_00, "USD"),
	}); err != nil {
		t.Fatal(err)
	}
	if err := app.PutAccount(domain.Account{
		ID: "loan", Name: "Auto Loan", Class: domain.ClassLiability, Type: domain.TypeLoan,
		Currency: "USD", OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared,
		OpeningBalance:  money.New(-10_000_00, "USD"),
		LiabilitySign:   domain.LiabilityNegativeOwed,
		MinPayment:      money.New(300_00, "USD"),
		DueDayOfMonth:   10,
		OriginationDate: time.Date(2025, time.January, 10, 0, 0, 0, 0, time.UTC),
		TermMonths:      48,
		InterestRateAPR: &initAPR,
	}); err != nil {
		t.Fatal(err)
	}
	for _, m := range []time.Month{time.January, time.February, time.March} {
		if _, err := host.Accounts.Transfer(ctx, accounts.Transfer{
			ID: fmt.Sprintf("pay-%d", m), FromAccountID: "chk", ToAccountID: "loan",
			Amount: money.New(300_00, "USD"), Day: time.Date(2026, m, 10, 0, 0, 0, 0, time.UTC),
			Description: "Payment",
		}); err != nil {
			t.Fatal(err)
		}
	}

	measureEdit := func(t *testing.T, edit accounts.Edit) (accounts.EditPreview, int, int64, kernel.Receipt) {
		t.Helper()
		prev, err := host.Accounts.PreviewEdit(ctx, edit)
		if err != nil {
			t.Fatalf("PreviewEdit: %v", err)
		}
		beforeParts := map[string]int64{}
		for _, tx := range app.Transactions() {
			if strings.HasPrefix(tx.ID, repay.InterestPrefix+"loan-") {
				beforeParts[tx.ID] = tx.Amount.Amount
			}
		}
		rec, err := host.Accounts.Edit(ctx, edit)
		if err != nil {
			t.Fatalf("Accounts.Edit: %v", err)
		}
		afterParts := map[string]int64{}
		for _, tx := range app.Transactions() {
			if strings.HasPrefix(tx.ID, repay.InterestPrefix+"loan-") {
				afterParts[tx.ID] = tx.Amount.Amount
			}
		}
		actualChanged := 0
		var actualDelta int64
		for id, oldAmt := range beforeParts {
			if afterParts[id] != oldAmt {
				actualChanged++
				actualDelta += oldAmt - afterParts[id]
			}
		}
		return prev, actualChanged, actualDelta, rec
	}

	// Case 1: Only pre-today payments (Jan, Feb, Mar). Changing APR to 8% + Balance to $9,200 owed
	// confirms the balance as of today (June 20), so 0 months and $0.00 change.
	form, err := host.Accounts.Form(ctx, "loan")
	if err != nil {
		t.Fatal(err)
	}
	newAPR := 8.0
	balUpd := accounts.BalanceUpdate{EntryID: "bal-corr-1", Target: money.New(9200_00, "USD"), Owed: true}
	edit := accounts.Edit{
		Draft:    form.Draft,
		Stamp:    form.Stamp,
		RateKind: accounts.RateWasWrong,
		Balance:  &balUpd,
	}
	edit.APR = &newAPR

	prev, actualChanged, actualDelta, rec := measureEdit(t, edit)
	if prev.Months != actualChanged || prev.OwedChange.Amount != actualDelta || actualChanged != 0 || actualDelta != 0 {
		t.Errorf("Case 1 (pre-today payments): PreviewEdit=(Months=%d, OwedChange=%v), Edit=(Months=%d, delta=%d), want all 0",
			prev.Months, prev.OwedChange, actualChanged, actualDelta)
	}
	if _, err := host.Kernel.Undo(ctx, rec); err != nil {
		t.Fatalf("Undo Case 1: %v", err)
	}

	// Case 2: Add a future payment (July 10, after today June 20) so it IS restated after the balance
	// confirmation on June 20; PreviewEdit must see both the new APR AND the confirmed $9,200 balance.
	if _, err := host.Accounts.Transfer(ctx, accounts.Transfer{
		ID: "pay-jul", FromAccountID: "chk", ToAccountID: "loan",
		Amount: money.New(300_00, "USD"), Day: time.Date(2026, time.July, 10, 0, 0, 0, 0, time.UTC),
		Description: "July payment",
	}); err != nil {
		t.Fatal(err)
	}
	form2, err := host.Accounts.Form(ctx, "loan")
	if err != nil {
		t.Fatal(err)
	}
	balUpd2 := accounts.BalanceUpdate{EntryID: "bal-corr-2", Target: money.New(9200_00, "USD"), Owed: true}
	edit2 := accounts.Edit{
		Draft:    form2.Draft,
		Stamp:    form2.Stamp,
		RateKind: accounts.RateWasWrong,
		Balance:  &balUpd2,
	}
	edit2.APR = &newAPR

	prev2, actualChanged2, actualDelta2, rec2 := measureEdit(t, edit2)
	if prev2.Months != actualChanged2 || prev2.OwedChange.Amount != actualDelta2 || actualChanged2 != 1 {
		t.Errorf("Case 2 (with July payment after today): PreviewEdit=(Months=%d, OwedChange=%v), Edit=(Months=%d, delta=%d), want Months=1 and matching delta",
			prev2.Months, prev2.OwedChange, actualChanged2, actualDelta2)
	}
	if _, err := host.Kernel.Undo(ctx, rec2); err != nil {
		t.Fatalf("Undo Case 2: %v", err)
	}
}
