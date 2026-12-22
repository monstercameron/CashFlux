// SPDX-License-Identifier: MIT

package appstate

import (
	"errors"
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/ledger"
)

func hardeningCard(id string, sign domain.LiabilitySign) domain.Account {
	return domain.Account{ID: id, Name: id, Currency: "USD", Type: domain.TypeCreditCard, Class: domain.ClassLiability,
		OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared, LiabilitySign: sign}
}

func bookedBalance(t *testing.T, app *App, id string) int64 {
	t.Helper()
	ac, ok := app.findAccount(id)
	if !ok {
		t.Fatalf("account %q missing", id)
	}
	bal, err := ledger.Balance(ac, app.Transactions())
	if err != nil {
		t.Fatal(err)
	}
	return bal.Amount
}

func TestTransfersRefuseArchivedAccounts(t *testing.T) {
	app := newApp(t, false)
	for _, id := range []string{"a", "b"} {
		if err := app.PutAccount(refsAccount(id)); err != nil {
			t.Fatal(err)
		}
	}
	b := storedAccount(app, "b")
	b.Archived = true
	if err := app.PutAccount(b); err != nil {
		t.Fatal(err)
	}
	p := TransferParams{FromAccountID: "a", ToAccountID: "b", AmountMinor: 100}
	if _, _, err := app.CreateTransferPair(p); err == nil {
		t.Error("CreateTransferPair accepted an archived account")
	}
	if n := len(app.Transactions()); n != 0 {
		t.Errorf("%d transactions posted", n)
	}
}

func TestAccountMethodsOnAMissingAppReturnAnError(t *testing.T) {
	var app *App
	calls := map[string]func() error{
		"PutAccount":       func() error { return app.PutAccount(refsAccount("a")) },
		"SetDefaultMember": func() error { return app.SetDefaultMember("m") },
		"Transfer": func() error {
			_, _, err := app.CreateTransferPair(TransferParams{FromAccountID: "a", ToAccountID: "b", AmountMinor: 1})
			return err
		},
	}
	for name, call := range calls {
		t.Run(name, func(t *testing.T) {
			if err := call(); !errors.Is(err, ErrDurabilityUnavailable) {
				t.Fatalf("err = %v, want ErrDurabilityUnavailable", err)
			}
		})
	}
}
