// SPDX-License-Identifier: MIT

package apphost

import (
	"slices"
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel/goals"
	"github.com/monstercameron/CashFlux/internal/kernel/notifications"
	"github.com/monstercameron/CashFlux/internal/kernel/settings"
	"github.com/monstercameron/CashFlux/internal/kernel/transactions"
)

// newWins returns the keys of the wins of one kind that nobody has seen, and then sees all.
func (u *undoing) newWins(kind string) []string {
	u.t.Helper()
	wins, err := u.h.Notifications.Wins(u.ctx)
	u.ok(err)
	var keys, out []string
	for _, w := range wins {
		if slices.Contains(keys, w.Key) {
			u.t.Errorf("two wins have the key %q, so the page has one row for both", w.Key)
		}
		if keys = append(keys, w.Key); w.New && string(w.Kind) == kind {
			out = append(out, w.Key)
		}
	}
	_, err = u.h.Notifications.Visit(u.ctx, keys...)
	u.ok(err)
	return out
}

func (u *undoing) wantNew(when, kind string, want ...string) {
	u.t.Helper()
	if got := u.newWins(kind); !slices.Equal(got, want) {
		u.t.Errorf("%s new are %q, want %q", when, got, want)
	}
}

// Two goals with one name are two wins, and a goal that gets another name is no new one.
func TestAWinIsAboutAGoalAndNotItsName(t *testing.T) {
	u := newUndoing(t)
	u.account("s", "Savings", domain.TypeSavings, 5000_00)
	kind := string(notifications.GoalReached)
	reach := func(id string) {
		u.done(u.h.Goals.Add(u.ctx, goals.Draft{ID: id, Name: "Trip", Measure: goals.Money, Currency: "USD", Target: new(dollars(100_00)), OwnerID: domain.GroupOwnerID}))
		aside, err := u.h.Goals.SetAside(u.ctx, goals.SetAside{ID: "for-" + id, GoalID: id, AccountID: "s", Amount: new(dollars(100_00))})
		u.done(aside.Receipt, err)
	}
	reach("g1")
	u.wantNew("after the first goal", kind, "reached:g1")
	reach("g2")
	u.wantNew("after the second goal of that name", kind, "reached:g2")
	goal, err := u.h.Goals.Goal(u.ctx, "g1")
	u.ok(err)
	edit := goals.Edit{Draft: goal.Form.Draft, Stamp: goal.Form.Stamp}
	edit.Name = "Japan"
	u.done(u.h.Goals.Edit(u.ctx, edit))
	u.wantNew("after another name", kind)
}

// A streak is one win for each step it reaches, and the next streak is another one.
func TestEveryStreakIsAWinOfItsOwn(t *testing.T) {
	u := newUndoing(t)
	kind := string(notifications.DaysWithoutSpend)
	start := u.now
	on := func(day int) { u.now = start.AddDate(0, 0, day-15) } // a day of April
	u.spend("one", "c-food", 5_00)                              // on April 10
	u.wantNew("on April 15", kind, "unspent:2026-04-11:3")
	on(16)
	u.wantNew("a day later", kind)
	on(18)
	u.wantNew("after a week", kind, "unspent:2026-04-11:7")
	on(19)
	amount := dollars(5_00)
	u.done(u.h.Transactions.Add(u.ctx, transactions.Draft{ID: "two", AccountID: "a", CategoryID: "c-food", Payee: "two", Amount: &amount, Day: aprilDay(19)}))
	on(20)
	u.wantNew("after a purchase", kind)
	on(23)
	u.wantNew("three days after it", kind, "unspent:2026-04-20:3")
	on(27)
	u.wantNew("a week after it", kind, "unspent:2026-04-20:7")
}

// A win of net worth is a step that was not reached before. A loss is none, and neither is another main currency. Who
// starts with savings gets the highest step only.
func TestALossIsNoWin(t *testing.T) {
	u := newUndoing(t)
	kind := string(notifications.NetWorthReached)
	u.wantNew("with $5,000.00", kind)
	u.account("s", "Savings", domain.TypeSavings, 21_000_00)
	u.wantNew("with $26,000.00", kind, "worth:USD:2500000")
	roof := u.spend("roof", "c-food", 11_000_00)
	u.wantNew("after a loss", kind)
	u.done(u.h.Kernel.Undo(u.ctx, roof))
	u.wantNew("after its Undo", kind)
	u.account("more", "More savings", domain.TypeSavings, 30_000_00)
	u.wantNew("with $56,000.00", kind, "worth:USD:5000000")
	draft := settings.BaseDraft{Code: "EUR", Worth: "1.25"}
	seen, err := u.h.Settings.PreviewBase(u.ctx, draft)
	u.ok(err)
	u.done(u.h.Settings.SetBase(u.ctx, draft, seen.Stamp))
	u.wantNew("in euros", kind)
}
