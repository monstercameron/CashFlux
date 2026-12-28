// SPDX-License-Identifier: MIT

package apphost

import (
	"bytes"
	"slices"
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel/categories"
	"github.com/monstercameron/CashFlux/internal/kernel/goals"
	"github.com/monstercameron/CashFlux/internal/store"
)

// A goal paid for a purchase what it had then, and got more money later. After joining, the account and the goal have other
// ids. That is no correction of the purchase, so the goal does not pay for it a second time.
func TestAGoalDoesNotPayAnewAfterJoining(t *testing.T) {
	house := func(name string) *books {
		e := newBooks(t)
		e.account("chk", name+" Checking", domain.TypeChecking, "USD", 1000_00)
		e.category("car", name+" car", categories.Spending)
		e.category("misc", "Other things", categories.Spending)
		target, first, more := dollars(500_00), dollars(50_00), dollars(100_00)
		_, err := e.h.Goals.Add(e.ctx, goals.Draft{ID: "fund", Name: name + " car", Measure: goals.Money, Currency: "USD", Target: &target,
			AccountID: "chk", OwnerID: domain.GroupOwnerID, CategoryID: "car"})
		e.ok(err)
		_, err = e.h.Goals.SetAside(e.ctx, goals.SetAside{ID: "first", GoalID: "fund", AccountID: "chk", Amount: &first})
		e.ok(err)
		_, err = e.add("tyres", "chk", "car", dollars(80_00), false, e.h.Kernel.Today())
		e.ok(err)
		_, err = e.h.Goals.SetAside(e.ctx, goals.SetAside{ID: "more", GoalID: "fund", AccountID: "chk", Amount: &more})
		e.ok(err)
		return e
	}
	paid := func(e *books) []int64 {
		var out []int64
		for _, goal := range e.app.Goals() {
			for _, entry := range goal.Spent {
				out = append(out, entry.Amount.Amount)
			}
		}
		return out
	}
	a, b := house("A"), house("B")
	older, err := store.Import(a.file())
	a.ok(err)
	for i := range older.Goals {
		for at := range older.Goals[i].Spent {
			older.Goals[i].Spent[at].Basis = "" // as before a goal remembered it
		}
	}
	for name, test := range map[string]struct {
		source []byte
		want   []int64
	}{"another household": {b.file(), []int64{50_00, 50_00}}, "an older copy": {snapshotOf(t, older), []int64{50_00}}} {
		_, _, raw := joined(t, a.file(), test.source)
		e := newBooks(t)
		e.open(raw)
		if got := paid(e); !slices.Equal(got, test.want) {
			t.Fatalf("%s: the goals paid %v, want %v", name, got, test.want)
		}
		receipt, err := e.add("other", "chk", "misc", dollars(1_00), false, e.h.Kernel.Today())
		e.ok(err)
		_, err = e.h.Kernel.Undo(e.ctx, receipt) // which looks at every goal
		e.ok(err)
		if got := paid(e); !slices.Equal(got, test.want) {
			t.Errorf("%s: after an Undo of something else the goals paid %v, want %v", name, got, test.want)
		}
		if once, _, twice := joined(t, raw, test.source); len(once.Goals) != len(test.want) || !bytes.Equal(raw, twice) {
			t.Errorf("%s: joining it again changes something", name)
		}
	}
}
