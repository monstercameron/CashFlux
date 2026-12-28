// SPDX-License-Identifier: MIT

package device_test

import (
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel/settings"
	"github.com/monstercameron/CashFlux/internal/money"
)

// Every file that brings a household hands in names, and so do the forms for workspaces.
func TestFilesHandInPlainNames(t *testing.T) {
	f := home(t)
	ctx := t.Context()
	ok(t, f.AddBook(ctx, "boat", "Bo\x00at\n"))
	if got := f.names(t); got != "Boat, Household" {
		t.Errorf("added %q", got)
	}
	refused(t, f.RenameBook(ctx, "boat", "House\x00hold"), "name: "+settings.ProblemName)
	bad := account("loan")
	bad.Name = "Boat\r\nloan\x00"
	ok(t, f.app.PutAccount(bad)) // as an earlier version kept it
	ok(t, f.app.PutTransaction(domain.Transaction{ID: "t", AccountID: "loan", Payee: "Ba\x00ker", Desc: "Bread", Date: time.Date(2026, 3, 12, 0, 0, 0, 0, time.UTC), Amount: money.New(-300, "USD")}))
	for name, data := range map[string][]byte{
		"backup": must(t, with(f.Backup, "")).Data, "workspace": must(t, with(f.BookFile, "boat")).Data,
	} {
		in := f.read(t, data, "")
		must(t, with(f.Accept, in.ID))
		for _, a := range f.app.Accounts() {
			if a.Name != "Boat loan" {
				t.Errorf("%s: the account is %q", name, a.Name)
			}
		}
		for _, p := range f.app.Transactions() {
			if p.Payee != "Baker" {
				t.Errorf("%s: the payment is %q", name, p.Payee)
			}
		}
		if len(f.app.Accounts()) != 1 || len(f.app.Transactions()) != 1 {
			t.Errorf("%s: %d accounts, %d payments", name, len(f.app.Accounts()), len(f.app.Transactions()))
		}
	}
}
