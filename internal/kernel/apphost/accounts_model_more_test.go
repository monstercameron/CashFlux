// SPDX-License-Identifier: MIT

package apphost_test

import (
	"slices"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/accounts"
	"github.com/monstercameron/CashFlux/internal/kernel/goals"
	"github.com/monstercameron/CashFlux/internal/kernel/transactions"
	"github.com/monstercameron/CashFlux/internal/money"
)

// amSaying is what somebody said that an account held at the end of a day. When it was that very day, known are the entries
// for it that were there. They stay in the balance whatever becomes of them, and only what came later is on top.
type amSaying struct {
	minor int64
	onDay bool
	known map[string]bool
}

// known adds an entry of an account, or its side of a transfer, to what was in the balance of a day.
func (h *amHome) known(accountID string, day time.Time, group, id string) {
	said, there := h.said[accountID][day]
	for _, t := range h.books().entries[accountID] {
		if there && (t.ID == id || group != "" && t.TransferGroupID == group) {
			said.known[t.ID] = true
		}
	}
}

// says is what the account holds at the end of the day by that.
func (s amSaying) says(rows []domain.Transaction, day time.Time) int64 {
	sum := s.minor
	for _, t := range rows {
		if s.onDay && t.Date.Equal(day) && !t.IsBalanceCheckpoint() && !s.known[t.ID] {
			sum += t.Amount.Amount
		}
	}
	return sum
}

// is compares a figure with the one worked out by hand.
func (h *amHome) is(what string, got, want any) {
	h.Helper()
	h.seen["compared"]++
	if got != want {
		h.Errorf("seed %d after %d changes, %s: %v, by hand %v", h.seed, len(h.steps), what, got, want)
	}
}

// transfer moves money, and holds what the form said before against what is there afterwards.
func (h *amHome) transfer() {
	from, to := h.someAccount(), h.someAccount()
	t := accounts.Transfer{ID: h.id("m"), FromAccountID: from.ID, ToAccountID: to.ID, Amount: money.New(h.amount(), from.Currency), Day: h.day(), Description: "Moved"}
	if from.Currency != to.Currency && h.rnd.IntN(2) == 0 {
		t.Received = mcAmt(h.amount(), to.Currency)
	}
	if h.rnd.IntN(3) == 0 {
		t.Fee = mcAmt(1+h.rnd.Int64N(500), from.Currency)
	}
	before := h.books()
	says, err := h.host.Accounts.PreviewTransfer(h.ctx, t)
	if err == nil {
		t.Shown = &says
	}
	if !h.do("transfer", func() (kernel.Receipt, error) { r, err := h.host.Accounts.Transfer(h.ctx, t); return r.Receipt, err }) {
		return
	}
	h.must(err)
	day := h.today()
	if t.Day.After(day) {
		day = t.Day
	}
	fee, arrives := int64(0), int64(0)
	if t.Fee != nil {
		fee = t.Fee.Amount
	}
	if t.Received != nil {
		arrives = t.Received.Amount
	} else {
		arrives, _ = before.in(t.Amount.Amount, from.Currency, to.Currency)
	}
	h.is("the transfer form, what arrives", says.Arrives, money.New(arrives, to.Currency))
	h.is("the transfer form, the first account before", says.From.Before.Amount, before.held(from, day))
	h.is("the transfer form, the second account before", says.To.Before.Amount, before.held(to, day))
	h.is("the transfer form, the first account after", says.From.After.Amount, h.books().held(from, day))
	h.is("the transfer form, the second account after", says.To.After.Amount, h.books().held(to, day))
	if len(from.SaidBalances)+len(to.SaidBalances) == 0 && from.InterestRateAPR == nil && to.InterestRateAPR == nil {
		// Else a correction takes a part of it, or all, and interest is booked next to it.
		h.is("the transfer form, what leaves", says.From.Change.Amount, -t.Amount.Amount-fee)
		h.is("the transfer form, what comes", says.To.Change.Amount, arrives)
	}
}

// correct says what an account held on a day.
func (h *amHome) correct() {
	a, day := h.someAccount(), h.today()
	if h.rnd.IntN(2) == 0 {
		day = day.AddDate(0, 0, -h.rnd.IntN(50))
	}
	update := accounts.BalanceUpdate{EntryID: h.id("c"), Target: money.New(h.amount(), a.Currency), Owed: amOwing[a.Type] != "", Day: day, Description: "Corrected"}
	want := update.Target.Amount
	if update.Owed {
		want = -want
	}
	before := h.books().held(a, day)
	says, err := h.host.Accounts.PreviewBalance(h.ctx, a.ID, update)
	h.must(err)
	h.is("the balance form, now", says.Now.Amount, before)
	h.is("the balance form, the difference", says.Difference.Amount, want-before)
	if h.do("correction", func() (kernel.Receipt, error) { return h.host.Accounts.SetBalance(h.ctx, a.ID, update) }) {
		if h.said[a.ID] == nil {
			h.said[a.ID] = map[time.Time]amSaying{}
		}
		now := amSaying{minor: want, onDay: day.Equal(h.today()), known: map[string]bool{}}
		for _, t := range h.books().entries[a.ID] {
			now.known[t.ID] = !t.Date.After(day)
		}
		h.said[a.ID][day] = now
	}
}

// change edits, removes or splits an entry.
func (h *amHome) change() {
	t, ok := h.someEntry()
	if !ok || t.IsBalanceCheckpoint() {
		return
	}
	switch h.rnd.IntN(4) {
	case 0:
		h.do("removal", func() (kernel.Receipt, error) {
			return h.host.Transactions.Remove(h.ctx, []transactions.Ref{h.ref(t.ID)})
		})
	case 1:
		size := max(t.Amount.Amount, -t.Amount.Amount)
		lines := []transactions.SplitLine{{ID: "l1", CategoryID: "fun", Amount: mcAmt(1+size/3, t.Amount.Currency)}, {ID: "l2", CategoryID: "fun", MemberID: "ann"}}
		h.do("split", func() (kernel.Receipt, error) {
			return h.host.Transactions.Split(h.ctx, transactions.Split{Ref: h.ref(t.ID), Lines: lines})
		})
	default:
		form, err := h.host.Transactions.Form(h.ctx, t.ID, transactions.Seed{})
		h.must(err)
		form.Amount, form.Day = mcAmt(h.amount(), t.Amount.Currency), h.day()
		if h.do("edit", func() (kernel.Receipt, error) { return h.host.Transactions.Edit(h.ctx, form.Edit) }) && t.Date.Before(form.Day) {
			h.known(t.AccountID, form.Day, t.TransferGroupID, t.ID) // it was in the balance of that day from an earlier one
			h.known(t.TransferAccountID, form.Day, t.TransferGroupID, t.ID)
		}
	}
}

// statement compares an account with a statement: it ticks some entries, books the rest and finishes, or stops half way.
func (h *amHome) statement() {
	a, day := h.someAccount(), h.today().AddDate(0, 0, -h.rnd.IntN(20))
	if amOwing[a.Type] == "" && a.Type != domain.TypeChecking && a.Type != domain.TypeSavings {
		return
	}
	s := accounts.Statement{Balance: mcAmt(h.books().held(a, day)+h.rnd.Int64N(3), a.Currency), Day: day}
	h.do("statement", func() (kernel.Receipt, error) { return h.host.Accounts.KeepStatement(h.ctx, a.ID, s) })
	now, err := h.host.Accounts.Reconciliation(h.ctx, a.ID, nil)
	h.must(err)
	for i, row := range now.Open {
		if i < 4 || h.rnd.IntN(2) == 0 {
			h.do("tick", func() (kernel.Receipt, error) { return h.host.Accounts.SetCleared(h.ctx, a.ID, true, row.ID) })
		}
	}
	if h.rnd.IntN(3) == 0 {
		return
	}
	now, err = h.host.Accounts.Reconciliation(h.ctx, a.ID, nil)
	h.must(err)
	delete(h.said, a.ID)
	h.do("adjustment", func() (kernel.Receipt, error) {
		return h.host.Accounts.AdjustToStatement(h.ctx, a.ID, accounts.Adjustment{EntryID: h.id("x"), Statement: now.Statement, Difference: now.Difference, Description: "Adjusted"})
	})
	if h.do("finish", func() (kernel.Receipt, error) {
		r, err := h.host.Accounts.FinishReconciliation(h.ctx, a.ID, accounts.Finish{Statement: now.Statement})
		return r.Receipt, err
	}) && h.rnd.IntN(3) == 0 {
		h.do("reopening", func() (kernel.Receipt, error) {
			return h.host.Accounts.ReopenReconciliation(h.ctx, a.ID, now.Statement.Day)
		})
	}
}

// aside sets something aside for a goal or takes it out.
func (h *amHome) aside() {
	b, a := h.books(), h.someAccount()
	list := b.goals
	if len(list) == 0 {
		return
	}
	goal, id := amOne(h, list...), h.id("s")
	if h.rnd.IntN(3) == 0 && len(goal.Allocations) > 0 {
		from := amOne(h, goal.Allocations...)
		h.do("take out", func() (kernel.Receipt, error) {
			return h.host.Goals.TakeOut(h.ctx, goals.TakeOut{ID: id, GoalID: goal.ID, AccountID: from.AccountID, Amount: mcAmt(1+h.rnd.Int64N(max(1, from.Amount.Amount)), from.Amount.Currency)})
		})
		return
	}
	size := mcAmt(h.amount(), h.base) // mostly more than there is, or in another currency
	if holds := slices.DeleteFunc(b.inUse(""), func(a domain.Account) bool { return b.kind(a) != "cash" || b.now(a) <= 0 }); len(holds) > 0 && h.rnd.IntN(4) > 0 {
		a = amOne(h, holds...)
		size = mcAmt(1+h.rnd.Int64N(max(1, b.now(a))), a.Currency)
	}
	h.do("set aside", func() (kernel.Receipt, error) {
		r, err := h.host.Goals.SetAside(h.ctx, goals.SetAside{ID: id, GoalID: goal.ID, AccountID: a.ID, Amount: size, Day: h.today()})
		return r.Receipt, err
	})
}

// sweep makes a rule for spare money, or does what one suggests.
func (h *amHome) sweep() {
	list, err := h.host.Accounts.Sweeps(h.ctx)
	h.must(err)
	if len(list.Suggestions) > 0 && h.rnd.IntN(2) == 0 {
		s := amOne(h, list.Suggestions...)
		h.do("sweep", func() (kernel.Receipt, error) {
			r, err := h.host.Accounts.ApproveSweep(h.ctx, s, "Swept")
			return r.Receipt, err
		})
		return
	}
	form, err := h.host.Accounts.SweepForm(h.ctx)
	h.must(err)
	if len(form.From) == 0 {
		return
	}
	from, to := amOne(h, form.From...), amOne(h, form.To...)
	h.do("sweep rule", func() (kernel.Receipt, error) {
		return h.host.Accounts.AddSweepRule(h.ctx, accounts.SweepDraft{ID: h.id("w"), FromAccountID: from.AccountID, ToAccountID: to.AccountID, Keep: money.New(h.amount(), from.Balance.Currency)})
	})
}

// keep puts an account away or brings one back, or changes whether it counts.
func (h *amHome) keep() {
	list := h.books().accounts
	away := slices.IndexFunc(list, func(a domain.Account) bool { return a.Archived })
	if away >= 0 && h.rnd.IntN(2) == 0 {
		h.do("restore", func() (kernel.Receipt, error) { return h.host.Accounts.SetArchived(h.ctx, list[away].ID, false) })
		return
	}
	a := h.someAccount()
	if h.rnd.IntN(2) == 0 && len(list) > 5 {
		h.do("archive", func() (kernel.Receipt, error) { return h.host.Accounts.SetArchived(h.ctx, a.ID, true) })
		return
	}
	form, err := h.host.Accounts.Form(h.ctx, a.ID)
	h.must(err)
	form.ExcludeNetWorth = !form.ExcludeNetWorth
	h.do("leave out", func() (kernel.Receipt, error) { return h.host.Accounts.Edit(h.ctx, form.Edit) })
}
