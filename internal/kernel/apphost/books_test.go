// SPDX-License-Identifier: MIT

package apphost

import (
	"context"
	"io"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/accountedit"
	"github.com/monstercameron/CashFlux/internal/appstate"
	"github.com/monstercameron/CashFlux/internal/device"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/accounts"
	"github.com/monstercameron/CashFlux/internal/kernel/categories"
	"github.com/monstercameron/CashFlux/internal/kernel/household"
	"github.com/monstercameron/CashFlux/internal/kernel/settings"
	"github.com/monstercameron/CashFlux/internal/kernel/transactions"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/store"
)

// books are a household with one owner, a clock that a test moves, and every area.
type books struct {
	t   *testing.T
	ctx context.Context
	app *appstate.App
	h   *Host
	dev *household.Memory
	now time.Time
}

func newBooks(t *testing.T) *books {
	t.Helper()
	e := emptyBooks(t)
	_, err := e.h.Household.AddPerson(e.ctx, household.PersonDraft{ID: "m1", Name: "Alice", Role: domain.RoleOwner})
	e.ok(err)
	_ = e.dev.Choose("m1")
	e.category("c-food", "Food", categories.Spending)
	e.category("c-pay", "Salary", categories.Income)
	return e
}

// emptyBooks are books of nobody yet.
func emptyBooks(t *testing.T) *books {
	t.Helper()
	app, err := appstate.New(io.Discard, false)
	if err != nil {
		t.Fatal(err)
	}
	e := &books{t: t, ctx: t.Context(), app: app, dev: new(household.Memory), now: time.Date(2026, time.April, 15, 18, 0, 0, 0, time.FixedZone("EDT", -4*3600))}
	app.SetClock(func() time.Time { return e.now })
	e.h, err = New(app, Options{Device: e.dev, Settings: device.New(app, device.Options{})})
	e.ok(err)
	return e
}

func (e *books) ok(err error) {
	e.t.Helper()
	if err != nil {
		e.t.Fatal(err)
	}
}

func (e *books) category(id, name string, kind categories.Kind) {
	e.t.Helper()
	_, err := e.h.Categories.Add(e.ctx, categories.Draft{ID: id, Name: name, Kind: kind})
	e.ok(err)
}

func (e *books) account(id, name string, typ domain.AccountType, cur string, opening int64) {
	e.t.Helper()
	d := accounts.Draft{ID: id, Details: accountedit.Details{Name: name, Type: typ, Currency: cur, OwnerID: domain.GroupOwnerID}}
	if opening != 0 {
		d.Start = &accounts.Start{Amount: money.New(opening, cur)}
	}
	_, err := e.h.Accounts.Add(e.ctx, d)
	e.ok(err)
}

func (e *books) day(d int) time.Time { return time.Date(2026, time.April, d, 0, 0, 0, 0, time.UTC) }

func (e *books) add(id, acct, cat string, amt money.Money, in bool, day time.Time) (kernel.Receipt, error) {
	e.now = e.now.Add(time.Minute)
	return e.h.Transactions.Add(e.ctx, transactions.Draft{ID: id, AccountID: acct, CategoryID: cat, Payee: id, Amount: &amt, ComesIn: in, Day: day})
}

func (e *books) rate(code, worth string) {
	e.t.Helper()
	edit := settings.RateEdit{RateDraft: settings.RateDraft{Code: code, Worth: worth, Day: e.h.Kernel.Today()}}
	now, err := e.h.Settings.Currencies(e.ctx)
	e.ok(err)
	for _, r := range now.Rates {
		if r.Code == code {
			edit.Stamp = r.Stamp
		}
	}
	_, err = e.h.Settings.SetRate(e.ctx, edit)
	e.ok(err)
}

func (e *books) file() []byte {
	e.t.Helper()
	ds, err := e.app.Store().Snapshot()
	e.ok(err)
	raw, err := store.Export(ds)
	e.ok(err)
	return raw
}

func (e *books) balance(id string) money.Money {
	e.t.Helper()
	b, err := e.h.Accounts.Balance(e.ctx, id)
	e.ok(err)
	return b.Now
}

func (e *books) open(raw []byte) {
	e.t.Helper()
	ds, err := store.Import(raw)
	e.ok(err)
	e.ok(e.app.Store().Load(ds))
	e.ok(e.app.AfterReversal())
}
