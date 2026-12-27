// SPDX-License-Identifier: MIT

package apphost

import (
	"io"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/appstate"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel/accounts"
	"github.com/monstercameron/CashFlux/internal/kernel/duplicates"
	"github.com/monstercameron/CashFlux/internal/kernel/loans"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/store"
)

func TestDuplicatesCompareMatchesLoanMergeBalance(t *testing.T) {
	now := time.Date(2026, 4, 2, 12, 0, 0, 0, time.UTC)
	apr := 6.0
	esc := money.New(300_00, "USD")
	app, err := appstate.New(io.Discard, false)
	if err != nil {
		t.Fatal(err)
	}
	app.SetClock(func() time.Time { return now })
	if err := app.Store().Load(store.Dataset{
		Settings: store.Settings{BaseCurrency: "USD"},
		Accounts: []domain.Account{
			{ID: "chk", Name: "Checking", Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "USD", OpeningBalance: money.New(10_000_00, "USD")},
			{ID: "home", Name: "Mortgage", Class: domain.ClassLiability, Type: domain.TypeMortgage, Currency: "USD",
				OpeningBalance: money.New(-200_000_00, "USD"), InterestRateAPR: &apr, MinPayment: money.New(1_500_00, "USD"), PaymentIncludes: &esc, DueDayOfMonth: 31},
		},
	}); err != nil {
		t.Fatal(err)
	}
	h, err := New(app, Options{})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := h.Accounts.Transfer(t.Context(), accounts.Transfer{
		ID: "p-mar", FromAccountID: "chk", ToAccountID: "home", Amount: money.New(1_500_00, "USD"), Day: time.Date(2026, 3, 31, 0, 0, 0, 0, time.UTC),
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := h.Accounts.Transfer(t.Context(), accounts.Transfer{
		ID: "p-apr", FromAccountID: "chk", ToAccountID: "home", Amount: money.New(1_500_00, "USD"), Day: time.Date(2026, 4, 1, 0, 0, 0, 0, time.UTC),
	}); err != nil {
		t.Fatal(err)
	}
	dp, err := h.Duplicates.Page(t.Context(), duplicates.View{})
	if err != nil {
		t.Fatal(err)
	}
	var group duplicates.Group
	for _, g := range append(dp.Likely, dp.Unclear...) {
		if g.Account == "Mortgage" || g.Account == "Checking" {
			group = g
			break
		}
	}
	if len(group.Entries) < 2 {
		t.Fatalf("expected duplicate group, got Likely=%d Unclear=%d", len(dp.Likely), len(dp.Unclear))
	}
	cmpRes, err := h.Duplicates.Compare(t.Context(), group.Entries[0].TransactionID, nil)
	if err != nil {
		t.Fatal(err)
	}
	var previewAfter money.Money
	for _, ef := range cmpRes.Effects {
		if ef.AccountID == "home" {
			previewAfter = ef.After
		}
	}
	if _, err := h.Duplicates.Merge(t.Context(), duplicates.Merge{
		Group: cmpRes.Entries, TickedIDs: cmpRes.Ticked,
	}); err != nil {
		t.Fatal(err)
	}
	lp, err := h.Loans.Page(t.Context(), loans.View{AccountID: "home"})
	if err != nil {
		t.Fatal(err)
	}
	if previewAfter != *lp.Loan.Owed {
		t.Errorf("Duplicates.Compare previewed Mortgage owed=%v, actual post-merge owed=%v (diff=%d)",
			previewAfter, *lp.Loan.Owed, previewAfter.Amount-lp.Loan.Owed.Amount)
	}
}
