// SPDX-License-Identifier: MIT

package apphost

import (
	"testing"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/accounts"
	"github.com/monstercameron/CashFlux/internal/kernel/activity"
	"github.com/monstercameron/CashFlux/internal/kernel/transactions"
)

// matching is a household whose checking account is matched with statements.
type matching struct{ *undoing }

func newMatching(t *testing.T) matching {
	m := matching{newUndoing(t)}
	m.pay("t", 30_00, 10)
	return m
}

func (m matching) pay(id string, minor int64, day int) kernel.Receipt {
	m.t.Helper()
	amount := dollars(minor)
	return m.done(m.h.Transactions.Add(m.ctx, transactions.Draft{ID: id, AccountID: "a", CategoryID: "c-food", Payee: id, Amount: &amount, Cleared: true, Day: aprilDay(day)}))
}

func (m matching) cost(id string, minor int64) kernel.Receipt {
	m.t.Helper()
	form, err := m.h.Transactions.Form(m.ctx, id, transactions.Seed{})
	m.ok(err)
	amount := dollars(minor)
	form.Edit.Amount = &amount
	return m.done(m.h.Transactions.Edit(m.ctx, form.Edit))
}

func (m matching) match(day int, balance int64) kernel.Receipt {
	m.t.Helper()
	says := dollars(balance)
	out, err := m.h.Accounts.FinishReconciliation(m.ctx, "a", accounts.Finish{Statement: accounts.Statement{Day: aprilDay(day), Balance: &says}})
	return m.done(out.Receipt, err)
}

func (m matching) rename(name string) kernel.Receipt {
	m.t.Helper()
	return m.done(m.editAccount("a", func(e *accounts.Edit) { e.Name = name }))
}

// through is the day of the newest statement that the account counts as matched with, 0 for none.
func (m matching) through() int {
	m.t.Helper()
	d, err := m.h.Accounts.Details(m.ctx, "a", 10)
	m.ok(err)
	if d.Matched.IsZero() {
		return 0
	}
	return d.Matched.Day()
}

func (m matching) wantThrough(when string, day int) {
	m.t.Helper()
	if got := m.through(); got != day {
		m.t.Errorf("%s the account is matched through day %d, want %d", when, got, day)
	}
}

func (m matching) plan(entryID string) activity.Plan {
	m.t.Helper()
	plan, err := m.h.Activity.Plan(m.ctx, entryID)
	m.ok(err)
	return plan
}

func (m matching) undone(entryID string) {
	m.t.Helper()
	if got := m.undo(entryID); got != "" {
		m.t.Fatalf("refused: %q", got)
	}
}

// The statement was matched with the correction of a payment. Undoing the correction opens it again, and
// putting the correction back closes it.
func TestUndoOpensAStatementThatNoLongerAddsUp(t *testing.T) {
	m := newMatching(t)
	corrected := m.cost("t", 40_00)
	m.match(14, 4960_00)
	m.wantThrough("before", 14)
	if plan := m.plan(corrected.EntryID); len(plan.Reopens) != 1 || !plan.Reopens[0].Day.Equal(aprilDay(14)) {
		t.Errorf("the page says that %+v is opened", plan.Reopens)
	}
	m.undone(corrected.EntryID)
	m.wantThrough("after the undo", 0)
	now, err := m.h.Accounts.Reconciliation(m.ctx, "a", nil)
	m.ok(err)
	if now.Statement.Balance == nil || *now.Statement.Balance != dollars(4960_00) || !now.Statement.Day.Equal(aprilDay(14)) {
		t.Errorf("the statement to match again is %+v", now.Statement)
	}
	m.undone(corrected.EntryID) // puts it back
	m.wantThrough("with the correction put back", 14)
	m.undone(corrected.EntryID)
	m.wantThrough("after undoing it once more", 0)
}

// What an undo opened is no reason to keep older changes of the account from being undone.
func TestAnOpenedStatementLeavesTheOtherChangesOfTheAccount(t *testing.T) {
	m := newMatching(t)
	named := m.rename("Everyday")
	corrected := m.cost("t", 40_00)
	m.match(14, 4960_00)
	m.undone(corrected.EntryID)

	plan := m.plan(named.EntryID)
	if plan.Blocked != activity.NotBlocked || len(plan.Also) != 1 {
		t.Fatalf("undoing the older name is blocked by %q and takes %d others along", plan.Blocked, len(plan.Also))
	}
	m.undone(named.EntryID)
	m.wantThrough("after undoing the name", 0)
	form, err := m.h.Accounts.Form(m.ctx, "a")
	m.ok(err)
	if form.Name != "Checking" {
		t.Errorf("the account is called %q", form.Name)
	}
}

// Somebody changed the account after an undo had opened its statement. The correction can still be put
// back, and leaves that change and the open statement as they are.
func TestPuttingBackLeavesAnAccountThatChangedSince(t *testing.T) {
	m := newMatching(t)
	corrected := m.cost("t", 40_00)
	m.match(14, 4960_00)
	m.undone(corrected.EntryID)
	m.rename("Everyday")
	m.undone(corrected.EntryID)
	m.wantThrough("with the correction put back", 0)
	balance, err := m.h.Accounts.Balance(m.ctx, "a")
	m.ok(err)
	form, err := m.h.Accounts.Form(m.ctx, "a")
	m.ok(err)
	if balance.Now != dollars(4960_00) || form.Name != "Everyday" {
		t.Errorf("%q holds %v", form.Name, balance.Now)
	}
}

// A change opened a match, and another payment it covers changed since. The match does not come back.
func TestAMatchThatNoLongerAddsUpDoesNotComeBack(t *testing.T) {
	m := newMatching(t)
	m.pay("u", 5_00, 11)
	m.match(14, 4965_00)
	corrected := m.cost("t", 40_00)
	m.wantThrough("after the correction", 0)
	m.undone(corrected.EntryID)
	m.wantThrough("after undoing it at once", 14)
	corrected = m.cost("t", 40_00)
	m.cost("u", 6_00)
	m.undone(corrected.EntryID)
	m.wantThrough("with the other payment changed", 0)
}

// Books of an earlier version hold a match that does not add up. An undo right after a change is exact.
func TestTheUndoRightAfterAChangeIsExact(t *testing.T) {
	m := newMatching(t)
	m.match(14, 4970_00)
	payment, _, err := m.app.Store().GetTransaction("t")
	m.ok(err)
	payment.Amount.Amount -= 1_00
	m.ok(m.app.Store().PutTransaction(payment))
	before, _, err := m.app.Store().GetAccount("a")
	m.ok(err)
	mended := m.cost("t", 30_00) // adds up again
	m.done(m.h.Kernel.Undo(m.ctx, mended))
	after, _, err := m.app.Store().GetAccount("a")
	m.ok(err)
	if len(before.Reconciliations) != 1 || len(after.Reconciliations) != 1 {
		t.Errorf("%d matches before and %d after", len(before.Reconciliations), len(after.Reconciliations))
	}
}
