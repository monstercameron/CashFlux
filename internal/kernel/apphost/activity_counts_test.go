// SPDX-License-Identifier: MIT

package apphost

import (
	"fmt"
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/accounts"
	"github.com/monstercameron/CashFlux/internal/kernel/activity"
	"github.com/monstercameron/CashFlux/internal/kernel/goals"
	"github.com/monstercameron/CashFlux/internal/kernel/settings"
	"github.com/monstercameron/CashFlux/internal/kernel/tasks"
	"github.com/monstercameron/CashFlux/internal/kernel/transactions"
	"github.com/monstercameron/CashFlux/internal/money"
)

// latest is the newest change as Activity lists it.
func (e *books) latest() activity.Change {
	e.t.Helper()
	page, err := e.h.Activity.Page(e.ctx, activity.View{Limit: 5})
	e.ok(err)
	return page.Days[0].Changes[0]
}

func (e *books) counts(what, name string, records int) {
	e.t.Helper()
	if c := e.latest(); c.Name != name || c.Records != records {
		e.t.Errorf("%s: Activity says %q and counts %d, want %q and %d", what, c.Name, c.Records, name, records)
	}
}

// The next to-do of a series comes with the one that was finished, and so do its steps. Nobody finished two.
func TestActivityCountsTheToDosThatWereFinished(t *testing.T) {
	e := newBooks(t)
	for _, d := range []tasks.Draft{
		{ID: "a", Fields: tasks.Fields{Title: "Do", Due: e.day(15), Repeat: tasks.Monthly}}, {ID: "s", ParentID: "a", Fields: tasks.Fields{Title: "Step"}},
		{ID: "b", Fields: tasks.Fields{Title: "Call", Due: e.day(15), Repeat: tasks.Weekly}}, {ID: "c", Fields: tasks.Fields{Title: "Write"}},
	} {
		_, err := e.h.Tasks.Add(e.ctx, d)
		e.ok(err)
	}
	one, err := e.h.Tasks.Complete(e.ctx, "a")
	e.ok(err)
	e.counts("one to-do was finished", "Do", 1)
	_, err = e.h.Kernel.Undo(e.ctx, one.Receipt)
	e.ok(err)
	e.counts("that was undone", "Do", 1)
	_, err = e.h.Tasks.Complete(e.ctx, "a", "b", "c")
	e.ok(err)
	e.counts("three to-dos were finished", "Do", 3)
	_, err = e.h.Tasks.Remove(e.ctx, "a~2", "b~2")
	e.ok(err)
	e.counts("two were removed, one with a step", "Do", 3)
}

// The two sides of a transfer are one, also when it is taken back or gone since.
func TestActivityCountsATransferOnce(t *testing.T) {
	e := newBooks(t)
	e.account("a", "Checking", domain.TypeChecking, "USD", 500_00)
	e.account("s", "Savings", domain.TypeSavings, "USD", 0)
	move, err := e.h.Accounts.Transfer(e.ctx, accounts.Transfer{ID: "tr", FromAccountID: "a", ToAccountID: "s", Amount: dollars(200_00), Day: e.day(15)})
	e.ok(err)
	e.counts("one transfer", "Savings", 1)
	moved := e.latest().ID
	_, err = e.add("shop", "a", "c-food", dollars(5_00), false, e.day(14))
	e.ok(err)
	var refs []transactions.Ref
	for _, txn := range e.app.Transactions() {
		stamp, err := kernel.Query(e.ctx, e.h.Kernel, func(r kernel.Reader) (kernel.Stamp, error) { return kernel.StampOf(r, kernel.Transactions, txn.ID) })
		e.ok(err)
		refs = append(refs, transactions.Ref{ID: txn.ID, Stamp: stamp})
	}
	if len(refs) != 3 || !move.Changed() {
		t.Fatalf("there are %d transactions", len(refs))
	}
	_, err = e.h.Transactions.Remove(e.ctx, refs)
	e.ok(err)
	if c := e.latest(); c.Records != 2 {
		t.Errorf("a transfer and a purchase were removed, and Activity counts %d", c.Records)
	}
	details, err := e.h.Activity.Change(e.ctx, moved)
	e.ok(err)
	if details.Change.Records != 1 {
		t.Errorf("the transfer that is gone counts %d", details.Change.Records)
	}
}

// The first exchange rate of a household makes its settings, and is named with its currency like every later one.
func TestActivityNamesTheFirstExchangeRate(t *testing.T) {
	e := newBooks(t)
	for _, rate := range []struct{ code, worth string }{{"EUR", "1.10"}, {"GBP", "1.30"}} {
		e.rate(rate.code, rate.worth)
		c := e.latest()
		want, err := money.ParseRate(rate.worth)
		e.ok(err)
		if got, ok := c.Fields[0].Now.(money.Rate); c.Name != rate.code || c.Fields[0].Key != activity.FieldExchange || !ok || got.Cmp(want) != 0 {
			t.Errorf("the rate of %s reads %q %+v", rate.code, c.Name, c.Fields)
		}
	}
}

// Activity says how much was set aside for a goal, in an account or not, and what was before.
func TestActivityNamesTheAmountSetAside(t *testing.T) {
	e := newBooks(t)
	_, err := e.h.Setup.SetCurrency(e.ctx, "USD", settings.WeekMonday)
	e.ok(err)
	e.account("s", "Savings", domain.TypeSavings, "USD", 900_00)
	target := dollars(500_00)
	_, err = e.h.Goals.Add(e.ctx, goals.Draft{ID: "g", Name: "Trip", OwnerID: domain.GroupOwnerID, Measure: goals.Money, Currency: "USD", Target: &target})
	e.ok(err)
	for i, want := range []string{"0 USD -> 5000 USD", "5000 USD -> 7000 USD"} {
		amount := dollars([]int64{50_00, 20_00}[i])
		_, err = e.h.Goals.SetAside(e.ctx, goals.SetAside{ID: fmt.Sprint("x", i), GoalID: "g", AccountID: "s", Amount: &amount})
		e.ok(err)
		c := e.latest()
		if got := fmt.Sprint(c.Fields[0].Before, " -> ", c.Fields[0].Now); c.Name != "Trip" || c.Fields[0].Key != activity.FieldAside || got != want {
			t.Errorf("setting %v aside reads %q %s %s, want %s", amount, c.Name, c.Fields[0].Key, got, want)
		}
	}
}
