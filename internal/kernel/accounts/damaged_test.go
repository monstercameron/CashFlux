// SPDX-License-Identifier: MIT

package accounts_test

import (
	"math"
	"strings"
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/accounts"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/money"
)

// canOpen fails the test unless everything that shows an account can be read.
func canOpen(t *testing.T, api accounts.API, id string) accounts.Form {
	t.Helper()
	page(t, api, accounts.View{})
	if _, err := api.Checks(t.Context()); err != nil {
		t.Fatalf("Update balances: %v", err)
	}
	for _, each := range []string{id, "spare"} {
		if _, err := api.Details(t.Context(), each, 90); err != nil {
			t.Fatalf("the account %s: %v", each, err)
		}
	}
	form, err := api.Form(t.Context(), id)
	if err != nil {
		t.Fatalf("its form: %v", err)
	}
	return form
}

// canWork fails the test unless money can be moved to the account and its balance be set.
func canWork(t *testing.T, api accounts.API, id string) {
	t.Helper()
	if _, err := api.Transfer(t.Context(), accounts.Transfer{ID: "moved", FromAccountID: "spare", ToAccountID: id, Amount: usd(1_00), Day: day(4)}); err != nil {
		t.Errorf("no money can be moved to it: %v", err)
	}
	if _, err := api.SetBalance(t.Context(), id, accounts.BalanceUpdate{EntryID: "entry", Target: usd(77_00)}); err != nil {
		t.Errorf("no balance can be set: %v", err)
	}
	if got, err := api.Balance(t.Context(), id); err != nil || got.Now != usd(77_00) {
		t.Errorf("it holds %v, %v", got.Now, err)
	}
}

// One damaged number in what was said about a balance refused every entry of its account, for good.
func TestADamagedSaidBalanceStopsNothing(t *testing.T) {
	most := int64(math.MaxInt64)
	for name, said := range map[string]domain.SaidBalance{
		"the largest balance":     {Day: day(5), Minor: most},
		"the smallest balance":    {Day: day(5), Minor: math.MinInt64},
		"entries beyond all sums": {Day: day(5), Minor: 5_00, Entered: &most},
		"known entries":           {Day: day(5), Minor: 5_00, Entered: &most, KnownTxnIDs: []string{"coffee"}},
		"an endless text":         {Day: day(5), Minor: 5_00, Text: strings.Repeat("x", domain.LongestText+1)},
	} {
		for _, id := range []string{"checking", "card"} {
			t.Run(name+" of "+id, func(t *testing.T) {
				f, api := household(t)
				account := record(t, f, kernel.Accounts, id)
				account.SaidBalances = []domain.SaidBalance{said}
				kerneltest.Seed(t, f, kernel.Accounts, account)
				canOpen(t, api, id)
				canWork(t, api, id)
			})
		}
	}
}

// A starting balance beyond every sum closed the page, the account and its form, so nobody could correct it. One in
// another currency than its account left the balance unknown, and the form refused the right one.
func TestADamagedStartingBalanceCanBeCorrected(t *testing.T) {
	for _, opening := range []money.Money{
		usd(math.MaxInt64), usd(math.MinInt64), usd(money.MaxKept + 1), usd(-money.MaxKept - 1), money.New(5_00, "EUR"), {Amount: 5_00, Currency: "usd"},
	} {
		for _, id := range []string{"checking", "card"} {
			f, api := household(t)
			account := record(t, f, kernel.Accounts, id)
			account.OpeningBalance = opening
			kerneltest.Seed(t, f, kernel.Accounts, account)
			form := canOpen(t, api, id)
			_, err := api.SetBalance(t.Context(), id, accounts.BalanceUpdate{EntryID: "entry", Target: usd(1_00)})
			wantProblems(t, err, accounts.ProblemOpening)
			_, err = api.PreviewTransfer(t.Context(), accounts.Transfer{ID: "moved", FromAccountID: "spare", ToAccountID: id, Amount: usd(1_00), Day: day(4)})
			wantProblems(t, err, accounts.ProblemOpening)

			form.Edit.Start = &accounts.Start{Amount: usd(5_00)}
			if _, err := api.Edit(t.Context(), form.Edit); err != nil {
				t.Fatalf("%s from %v: it cannot be corrected: %v", id, opening, err)
			}
			canWork(t, api, id)
		}
	}
}
