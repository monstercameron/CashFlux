// SPDX-License-Identifier: MIT

package apphost

import (
	"bytes"
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/accounts"
	"github.com/monstercameron/CashFlux/internal/kernel/recurring"
	"github.com/monstercameron/CashFlux/internal/kernel/workflows"
)

// Work a workflow does in the household of newPayday.
var (
	booksDue = workflows.Action{Kind: workflows.ActionPostRecurring}
	moves100 = workflows.Action{Kind: workflows.ActionTransfer, FromAccountID: "a", ToAccountID: "s", Amount: new(dollars(100_00))}
	asksToDo = workflows.Action{Kind: workflows.ActionCreateTask, Title: "Look at the bills"}
)

// newPayday is a household with a rent and a payment to a car loan that book themselves and are due today.
func newPayday(t *testing.T) *undoing {
	u := newUndoing(t)
	u.account("s", "Savings", domain.TypeSavings, 100_00)
	u.account("car", "Car loan", domain.TypeLoan, 16200_00)
	u.done(u.editAccount("car", func(e *accounts.Edit) { e.APR = new(7.4) }))
	for _, d := range []recurring.Draft{
		{ID: "rent", Name: "Rent", Amount: dollars(-900_00), CategoryID: "c-food"},
		{ID: "pay-car", Name: "Car payment", Amount: dollars(-620_00), PaysAccountID: "car"},
	} {
		d.Cadence, d.NextDue, d.AccountID, d.PostsItself = domain.CadenceMonthly, aprilDay(15), "a", true
		u.done(u.h.Recurring.Add(u.ctx, d))
	}
	return u
}

func (u *undoing) workflow(start workflows.Start, actions ...workflows.Action) {
	u.t.Helper()
	u.done(u.h.Workflows.Add(u.ctx, workflows.Draft{ID: "w", Name: "Payday", On: true, Start: start, Actions: actions}))
}

func (u *undoing) holds(when, accountID string, minor int64) {
	u.t.Helper()
	b, err := u.h.Accounts.Balance(u.ctx, accountID)
	u.ok(err)
	if b.Now != dollars(minor) {
		u.t.Errorf("%s %s holds %v, want %v", when, accountID, b.Now, dollars(minor))
	}
}

// exactly checks that a change goes back and comes again to the byte, right after it and from the Activity page.
func (u *undoing) exactly(before []byte, r kernel.Receipt) {
	u.t.Helper()
	after := dumpDatasetJSON(u.t, u.app)
	is := func(when string, want []byte) {
		u.t.Helper()
		if got := dumpDatasetJSON(u.t, u.app); !bytes.Equal(got, want) {
			at := 0
			for at < min(len(got), len(want)) && got[at] == want[at] {
				at++
			}
			u.t.Fatalf("%s the household differs:\nwant %q\ngot  %q", when, want[max(0, at-150):min(len(want), at+150)], got[max(0, at-150):min(len(got), at+150)])
		}
	}
	back, err := u.h.Kernel.Undo(u.ctx, r)
	u.done(back, err)
	is("after the Undo", before)
	u.done(u.h.Kernel.Undo(u.ctx, back))
	is("after the Redo", after)
	for range 2 {
		if code := u.undo(r.EntryID); code != "" {
			u.t.Fatalf("the Activity page refuses: %s", code)
		}
		is("after the Undo from Activity", before)
		if code := u.undo(r.EntryID); code != "" {
			u.t.Fatalf("the Activity page refuses to bring it back: %s", code)
		}
		is("after the Redo from Activity", after)
	}
}

// A run is one change, also with the payments it books: everything goes back and comes again with it.
func TestARunOfAWorkflowIsOneChange(t *testing.T) {
	u := newPayday(t)
	u.workflow(workflows.Start{Kind: workflows.StartManual}, asksToDo, booksDue, moves100)
	before := dumpDatasetJSON(t, u.app)
	ran, err := u.h.Workflows.Run(u.ctx, "w", "press")
	u.done(ran.Receipt, err)
	u.holds("after the run", "a", 5000_00-900_00-620_00-100_00)
	u.exactly(before, ran.Receipt)
}

// The same holds for a workflow that a purchase starts. What it books is followed up like any payment: the car loan
// gets its interest once.
func TestAPurchaseIsOneChangeWithTheRunItStarts(t *testing.T) {
	alone := newPayday(t)
	posted, err := alone.h.Recurring.PostDue(alone.ctx)
	alone.done(posted.Receipt, err)
	booked := len(alone.app.Transactions()) // two rows of the car payment, the rent and the interest
	owed, err := alone.h.Accounts.Balance(alone.ctx, "car")
	alone.ok(err)
	if booked != 4 || owed.Now == dollars(-16200_00+620_00) {
		t.Fatalf("%d transactions, and the loan stands at %v", booked, owed.Now)
	}

	u := newPayday(t)
	u.workflow(workflows.Start{Kind: workflows.StartTxnAdded}, booksDue, asksToDo)
	before := dumpDatasetJSON(t, u.app)
	bought := u.spend("movie", "c-food", 20_00)
	u.holds("after the run", "a", 5000_00-900_00-620_00-20_00)
	if got, want := len(u.app.Transactions()), booked+1; got != want {
		t.Errorf("%d transactions, want %d", got, want)
	}
	u.holds("after the run", "car", owed.Now.Amount)
	u.exactly(before, bought)
}

// A run that cannot do all of its work does none of it.
func TestARunThatFailsBooksNothing(t *testing.T) {
	u := newPayday(t)
	u.workflow(workflows.Start{Kind: workflows.StartManual}, asksToDo, booksDue, moves100)
	u.done(u.h.Accounts.SetArchived(u.ctx, "s", true))
	ran, err := u.h.Workflows.Run(u.ctx, "w", "press")
	u.done(ran.Receipt, err)
	u.holds("after a run that failed", "a", 5000_00)
	if tasks := u.app.Tasks(); len(tasks) != 0 {
		t.Errorf("half of it was done: %+v", tasks)
	}
}
