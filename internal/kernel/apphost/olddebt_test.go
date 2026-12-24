// SPDX-License-Identifier: MIT

package apphost

import (
	"io"
	"testing"

	"github.com/monstercameron/CashFlux/internal/appstate"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel/accounts"
	"github.com/monstercameron/CashFlux/internal/money"
)

// What the app books on a debt that still stores what is owed as a positive number can be corrected without
// a question, and then counts for what it is (#530).
func TestWhatTheAppBooksOnAnOldDebt(t *testing.T) {
	usd := func(n int64) money.Money { return money.New(n, "USD") }
	for name, tt := range map[string]struct {
		kind  domain.AccountType
		books func(*testing.T, *appstate.App, *Host) error
		want  int64 // the balance after it: 1,000.00 were owed
	}{
		"a bill that is charged to it": {domain.TypeCreditCard, func(t *testing.T, app *appstate.App, host *Host) error {
			return due(t, app, host, domain.Recurring{ID: "bill", Label: "Streaming", Amount: usd(-40_00), AccountID: "debt"})
		}, -1040_00},
		"a payment that is due, with the interest": {domain.TypeLoan, func(t *testing.T, app *appstate.App, host *Host) error {
			return due(t, app, host, domain.Recurring{ID: "bill", Label: "Debt payment", Amount: usd(-40_00), AccountID: "bank"})
		}, -970_00},
		"a transfer to it": {domain.TypeCreditCard, func(t *testing.T, _ *appstate.App, host *Host) error {
			_, err := host.Accounts.Transfer(t.Context(), accounts.Transfer{ID: "pay", FromAccountID: "bank", ToAccountID: "debt", Amount: usd(40_00), Description: "Payment"})
			return err
		}, -960_00},
	} {
		t.Run(name, func(t *testing.T) {
			app, err := appstate.New(io.Discard, false)
			if err != nil {
				t.Fatal(err)
			}
			host, err := New(app, Options{})
			if err != nil {
				t.Fatal(err)
			}
			rate := 12.0
			for _, account := range []domain.Account{
				{ID: "bank", Name: "Bank", Class: domain.ClassAsset, Type: domain.TypeChecking, OpeningBalance: usd(5000_00)},
				{ID: "debt", Name: "Debt", Class: domain.ClassLiability, Type: tt.kind, OpeningBalance: usd(1000_00), MinPayment: usd(40_00),
					InterestRateAPR: &rate, LiabilitySign: domain.LiabilityPositiveOwed},
			} {
				account.Currency, account.OwnerID, account.Scope = "USD", domain.GroupOwnerID, domain.ScopeShared
				if err := app.PutAccount(account); err != nil {
					t.Fatal(err)
				}
			}
			if err := tt.books(t, app, host); err != nil {
				t.Fatal(err)
			}
			found, err := host.Accounts.DebtRepairs(t.Context(), accounts.DebtQuery{Scope: accounts.OpenDebts})
			if err != nil || len(found.Rows) != 1 {
				t.Fatalf("%+v, %v", found, err)
			}
			if row := found.Rows[0]; row.State != accounts.DebtReady || row.After != usd(tt.want) {
				t.Errorf("%s with a balance of %v afterwards, want %v; it asks %q", row.State, row.After, usd(tt.want), row.Question)
			}
		})
	}
}

// due books a bill by itself on the day it is due.
func due(t *testing.T, app *appstate.App, host *Host, bill domain.Recurring) error {
	t.Helper()
	bill.NextDue, bill.Cadence, bill.Autopost = today(), domain.CadenceMonthly, true
	if err := app.PutRecurring(bill); err != nil {
		return err
	}
	posted, err := host.Recurring.PostDue(t.Context())
	if err == nil && posted.Count != 1 {
		t.Fatalf("%d bills were booked", posted.Count)
	}
	return err
}
