// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package accounts_test

import (
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/accounts"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/kernel/loans"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/repay"
	"github.com/monstercameron/CashFlux/internal/webui/webuitest"
)

func readTxn(t *testing.T, k *kernel.Kernel, id string) domain.Transaction {
	t.Helper()
	got, err := kernel.Query(t.Context(), k, func(r kernel.Reader) (domain.Transaction, error) {
		return kernel.Require(r, kernel.Transactions, id)
	})
	if err != nil {
		t.Fatal(err)
	}
	return got
}

func readAcct(t *testing.T, k *kernel.Kernel, id string) domain.Account {
	t.Helper()
	got, err := kernel.Query(t.Context(), k, func(r kernel.Reader) (domain.Account, error) {
		return kernel.Require(r, kernel.Accounts, id)
	})
	if err != nil {
		t.Fatal(err)
	}
	return got
}

// loanApp creates a webuitest.App whose Kernel has loans.Reactions() wired, so editing a loan in
// the Accounts drawer triggers the exact real interest recalculation hook and Undo.
func loanApp(t *testing.T, loan domain.Account) (*webuitest.App, accounts.API) {
	t.Helper()
	app := webuitest.New(t)
	k, err := kernel.New(kernel.Config{
		Storage:   app.Store,
		Clock:     app.Clock,
		Identity:  app.Identity,
		Reactions: loans.Reactions(),
		Observers: []kernel.Observer{told{app}},
	})
	if err != nil {
		t.Fatal(err)
	}
	app.Kernel = k
	checking := domain.Account{
		ID: "bank", Name: "Checking", OwnerID: domain.GroupOwnerID, Type: domain.TypeChecking, Class: domain.ClassAsset,
		Currency: "USD", OpeningBalance: money.New(500000, "USD"),
	}
	kerneltest.Seed(t, app.Fixture, kernel.Accounts, checking, loan)
	jan := time.Date(2026, time.January, 15, 0, 0, 0, 0, time.UTC)
	feb := time.Date(2026, time.February, 15, 0, 0, 0, 0, time.UTC)
	mar := time.Date(2026, time.March, 15, 0, 0, 0, 0, time.UTC)
	kerneltest.Seed(t, app.Fixture, kernel.Transactions,
		domain.Transaction{ID: "p-jan", AccountID: loan.ID, Date: jan, Amount: money.New(30000, "USD"), TransferAccountID: "bank", TransferGroupID: "tr-jan"},
		domain.Transaction{ID: "p-jan-out", AccountID: "bank", Date: jan, Amount: money.New(-30000, "USD"), TransferAccountID: loan.ID, TransferGroupID: "tr-jan"},
		domain.Transaction{ID: repay.ShareID(repay.InterestPrefix, loan.ID, jan), AccountID: loan.ID, Date: jan, Amount: money.New(-5000, "USD")},
		domain.Transaction{ID: "p-feb", AccountID: loan.ID, Date: feb, Amount: money.New(30000, "USD"), TransferAccountID: "bank", TransferGroupID: "tr-feb"},
		domain.Transaction{ID: "p-feb-out", AccountID: "bank", Date: feb, Amount: money.New(-30000, "USD"), TransferAccountID: loan.ID, TransferGroupID: "tr-feb"},
		domain.Transaction{ID: repay.ShareID(repay.InterestPrefix, loan.ID, feb), AccountID: loan.ID, Date: feb, Amount: money.New(-4875, "USD")},
		domain.Transaction{ID: "p-mar", AccountID: loan.ID, Date: mar, Amount: money.New(30000, "USD"), TransferAccountID: "bank", TransferGroupID: "tr-mar"},
		domain.Transaction{ID: "p-mar-out", AccountID: "bank", Date: mar, Amount: money.New(-30000, "USD"), TransferAccountID: loan.ID, TransferGroupID: "tr-mar"},
		domain.Transaction{ID: repay.ShareID(repay.InterestPrefix, loan.ID, mar), AccountID: loan.ID, Date: mar, Amount: money.New(-4750, "USD")},
	)
	return app, accounts.New(k)
}

func TestAccountsEditLoanDrawerAsksRateChoicePreviewsAndUndoes(t *testing.T) {
	loan := domain.Account{
		ID: "loan-1", Name: "Car loan", OwnerID: domain.GroupOwnerID, Type: domain.TypeLoan, Class: domain.ClassLiability,
		Currency: "USD", LiabilitySign: domain.LiabilityNegativeOwed,
		OpeningBalance: money.New(-1000000, "USD"), MinPayment: money.New(30000, "USD"),
	}.WithRateAPR(6)
	app, api := loanApp(t, loan)
	before := app.Store.Dump()

	s := open(t, app, api, "/accounts?edit=loan-1")
	s.WaitFor("edit form", func() bool { return s.Field("Interest per year (%)").Value() == "6" })
	if strings.Contains(s.Text(), "Was the old rate wrong, or did the rate change?") {
		t.Fatal("rate question appeared before rate changed")
	}

	// Change rate to 9%: question appears; saving without choosing is refused.
	s.Fill("Interest per year (%)", "9")
	s.WaitFor("rate question", has(s, "Was the old rate wrong, or did the rate change?"))
	s.Press("button", "Save changes")
	s.WaitFor("refusal", has(s, "Choose whether the old rate was wrong or the rate changed."))
	if !reflect.DeepEqual(before, app.Store.Dump()) {
		t.Fatal("refused save modified store")
	}

	// Choose "The rate changed" from 2026-03-01: preview says 1 booked month changes, Jan & Feb stay intact.
	s.Press("radio", "The rate changed")
	s.WaitFor("first day field", func() bool { return s.Field("First day of the new rate").Value() == "2026-03-18" })
	s.Fill("First day of the new rate", "2026-03-01")
	s.WaitFor("1-month preview", has(s, "1 recorded month changes. What you owe rises by"))

	s.Press("button", "Save changes")
	s.WaitFor("saved toast", has(s, "Changes saved"))

	janID := repay.ShareID(repay.InterestPrefix, "loan-1", time.Date(2026, time.January, 15, 0, 0, 0, 0, time.UTC))
	febID := repay.ShareID(repay.InterestPrefix, "loan-1", time.Date(2026, time.February, 15, 0, 0, 0, 0, time.UTC))
	marID := repay.ShareID(repay.InterestPrefix, "loan-1", time.Date(2026, time.March, 15, 0, 0, 0, 0, time.UTC))
	janTxn := readTxn(t, app.Kernel, janID)
	febTxn := readTxn(t, app.Kernel, febID)
	marTxn := readTxn(t, app.Kernel, marID)
	if janTxn.Amount.Amount != -5000 || febTxn.Amount.Amount != -4875 {
		t.Fatalf("earlier booked months changed: jan=%v feb=%v", janTxn.Amount, febTxn.Amount)
	}
	if marTxn.Amount.Amount == -4750 {
		t.Fatalf("March interest did not recalculate at 9%%: got %v", marTxn.Amount)
	}

	// Undo restores both the account's rate history and March's booked interest identically.
	s.Press("button", "Undo")
	s.WaitFor("undone store", func() bool { return reflect.DeepEqual(before, app.Store.Dump()) })
}

func TestAccountsEditCardAsksNoRateQuestion(t *testing.T) {
	card := domain.Account{
		ID: "card-1", Name: "Rewards Card", OwnerID: domain.GroupOwnerID, Type: domain.TypeCreditCard, Class: domain.ClassLiability,
		Currency: "USD", LiabilitySign: domain.LiabilityNegativeOwed,
		OpeningBalance: money.New(-50000, "USD"),
	}.WithRateAPR(19).WithRateChange(21, time.Date(2026, time.February, 1, 0, 0, 0, 0, time.UTC))
	app, api := household(t, card)
	s := open(t, app, api, "/accounts?edit=card-1")
	s.WaitFor("card rate", func() bool { return s.Field("Interest per year (%)").Value() == "21" })
	s.Fill("Interest per year (%)", "24")
	s.Flush()
	if strings.Contains(s.Text(), "Was the old rate wrong, or did the rate change?") {
		t.Fatal("card asked loan rate-change question")
	}
	s.Press("button", "Save changes")
	s.WaitFor("saved toast", has(s, "Changes saved"))
	saved := readAcct(t, app.Kernel, "card-1")
	if got, ok := saved.RateAPROn(time.Date(2026, time.March, 18, 0, 0, 0, 0, time.UTC)); !ok || got != 24 || len(saved.RateHistory) != 0 {
		t.Fatalf("card after save = rate(%v, %v), history=%+v", got, ok, saved.RateHistory)
	}
}

// Changing a loan's rate from a day after the last booked month changes zero booked months, yet
// still shows the rate-effect sentence because the rate differs from before.
func TestAccountsEditLoanDrawerSaysWhenChangedRateAffectsNoBookedMonths(t *testing.T) {
	loan := domain.Account{
		ID: "loan-1", Name: "Car loan", OwnerID: domain.GroupOwnerID, Type: domain.TypeLoan, Class: domain.ClassLiability,
		Currency: "USD", LiabilitySign: domain.LiabilityNegativeOwed,
		OpeningBalance: money.New(-1000000, "USD"), MinPayment: money.New(30000, "USD"),
	}.WithRateAPR(6)
	app, api := loanApp(t, loan)
	s := open(t, app, api, "/accounts?edit=loan-1")
	s.WaitFor("edit form", func() bool { return s.Field("Interest per year (%)").Value() == "6" })
	if strings.Contains(s.Text(), "No recorded months change") {
		t.Fatal("rate-effect sentence appeared before the rate changed")
	}
	s.Fill("Interest per year (%)", "9")
	s.Press("radio", "The rate changed")
	s.WaitFor("first day field", func() bool { return s.Field("First day of the new rate").Value() == "2026-03-18" })
	// First day after March's booked month so 0 booked months change while the rate still differs.
	s.Fill("First day of the new rate", "2026-04-01")
	s.WaitFor("zero-month rate effect", has(s, "No recorded months change. What you owe stays the same."))
}
