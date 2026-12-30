// SPDX-License-Identifier: MIT

package apphost

import (
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/household"
	"github.com/monstercameron/CashFlux/internal/money"
)

// TestNothingOldIsEverShown asks the same host again after everything that can change an answer: an edit,
// its undo, one that fails, a write that does not go through the kernel, as sync does, another member, a
// change of a role or a passcode, a restore and a wipe. What the host remembers of its reads must never show.
func TestNothingOldIsEverShown(t *testing.T) {
	device := new(household.Memory)
	app, h := newHost(t, Options{Device: device})
	k, ctx := h.Kernel, t.Context()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	for _, m := range []domain.Member{{ID: "ana", Name: "Ana", Role: domain.RoleOwner}, {ID: "ben", Name: "Ben", Role: domain.RoleOwner}} {
		must(app.PutMember(m))
	}
	must(device.Choose("ana"))
	account := app.Accounts()[0]
	payment := func(id string, cents int64) domain.Transaction {
		return domain.Transaction{ID: id, AccountID: account.ID, Desc: id, Date: time.Date(2026, 3, 1, 0, 0, 0, 0, time.UTC), Amount: money.New(-cents, account.Currency)}
	}
	must(app.PutTransaction(payment("p", 100)))

	// state is what a page has of the household: a record, whether there are any, and an answer that is kept.
	state := func(r kernel.Reader) (string, error) {
		return kernel.Cached(r, "test.state", "", []string{kernel.Transactions.Table(), kernel.Members.Table()}, nil, func() (string, error) {
			any, err := kernel.HasAny(r, kernel.Transactions)
			if err != nil {
				return "", err
			}
			all, err := kernel.List(r, kernel.Transactions)
			if err != nil {
				return "", err
			}
			members, err := kernel.List(r, kernel.Members)
			if err != nil {
				return "", err
			}
			says := fmt.Sprintf("%t %d", any, len(members))
			for _, one := range all {
				if one.ID == "p" || one.ID == "sync" {
					says += fmt.Sprintf(" %s=%d", one.ID, -one.Amount.Amount)
				}
			}
			return says, nil
		})
	}
	people := len(app.Members())
	shows := func(after, want string, member string, role domain.MemberRole) {
		t.Helper()
		want = fmt.Sprintf(want, people)
		for range 2 { // read, and then remembered
			got, err := kernel.Query(ctx, k, state)
			if err != nil || got != want {
				t.Errorf("after %s: %q, want %q (%v)", after, got, want, err)
			}
			if who := k.Actor(); who.MemberID != member || who.Role != role {
				t.Errorf("after %s: %+v is using the app, want %s, %s", after, who, member, role)
			}
		}
	}
	shows("the start", "true %d p=100", "ana", domain.RoleOwner)
	backup, err := app.ExportJSON()
	must(err)

	change := func(cents int64, fail error) (kernel.Receipt, error) {
		return k.Do(ctx, kernel.Command{Name: "test.change", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
			err := kernel.Put(tx, kernel.Transactions, payment("p", cents))
			return errors.Join(err, fail)
		}})
	}
	receipt, err := change(200, nil)
	must(err)
	shows("a change", "true %d p=200", "ana", domain.RoleOwner)
	_, err = k.Undo(ctx, receipt)
	must(err)
	shows("its undo", "true %d p=100", "ana", domain.RoleOwner)
	broken := errors.New("broken")
	if _, err := change(300, broken); !errors.Is(err, broken) {
		t.Fatalf("the change did not fail: %v", err)
	}
	shows("a change that failed", "true %d p=100", "ana", domain.RoleOwner)

	must(app.PutTransaction(payment("sync", 700)))
	shows("a payment from another device", "true %d p=100 sync=700", "ana", domain.RoleOwner)
	must(device.Choose("ben"))
	shows("a change of member", "true %d p=100 sync=700", "ben", domain.RoleOwner)
	must(app.PutMember(domain.Member{ID: "ben", Name: "Ben", Role: domain.RoleViewer}))
	shows("a change of role", "true %d p=100 sync=700", "ben", domain.RoleViewer)

	must(app.PutMember(domain.Member{ID: "ben", Name: "Ben", Role: domain.RoleOwner}))
	shows("the role came back", "true %d p=100 sync=700", "ben", domain.RoleOwner)
	must(device.KeepPINs(map[string]household.PIN{"ana": {}}))
	must(device.Choose(""))
	shows("a passcode for one and nobody chosen", "true %d p=100 sync=700", "", domain.RoleViewer)
	must(device.KeepPINs(nil))
	must(device.Choose("ben"))
	shows("no passcode any more", "true %d p=100 sync=700", "ben", domain.RoleOwner)
	must(app.PutMember(domain.Member{ID: "ben", Name: "Ben", Role: domain.RoleViewer}))

	must(app.ImportJSON(backup))
	shows("a restore", "true %d p=100", "ben", domain.RoleOwner)
	must(app.Wipe())
	if got, err := kernel.Query(ctx, k, func(r kernel.Reader) (bool, error) { return kernel.HasAny(r, kernel.Transactions) }); err != nil || got {
		t.Errorf("after a wipe there are transactions: %t, %v", got, err)
	}
}
