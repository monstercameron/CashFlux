// SPDX-License-Identifier: MIT

package figures

import (
	"fmt"
	"maps"
	"slices"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/engineenv"
	"github.com/monstercameron/CashFlux/internal/money"
)

// said is what a household says about a figure.
func said(h *Household, name string) string {
	v, err := h.Value(name)
	unit, unitErr := h.Unit(name)
	_, defined := h.Definition(name)
	return fmt.Sprint(v, v.Unit, v.Missing, err, unit, unitErr, defined)
}

// Months read from one Source, figures asked for in any order and those of a member must be the same as
// each worked out alone, in its own household and by its name's order.
func TestAskingLaterChangesNothing(t *testing.T) {
	plain, unrated := records(), records()
	plain.Data.Tasks = append(plain.Data.Tasks, domain.Task{ID: "mine", Title: "Mine", MemberID: "bob"})
	plain.Own = []Definition{{"kept", "income - health_score"}, {"round", "round"}}
	unrated.Data.Rates.Rates = map[string]money.Rate{}
	unrated.Data.Accounts[2].OwnerID = "bob" // Ann does not see the card and its interest.
	for name, r := range map[string]Records{"plain": plain, "without a rate": unrated} {
		for _, member := range []string{"", "ann", "bob"} {
			open := func() (*Source, error) { return Open(r) }
			if member != "" {
				open = func() (*Source, error) { return OpenFor(r, member) }
			}
			shared, err := open()
			if err != nil {
				t.Fatal(err)
			}
			for _, day := range []time.Time{on(time.October, 31), on(time.November, 30), on(time.December, 22)} {
				window := MonthOf(day)
				forward, err := shared.In(window)
				if err != nil {
					t.Fatal(err)
				}
				alone, err := open()
				if err != nil {
					t.Fatal(err)
				}
				backward, err := alone.In(window)
				if err != nil {
					t.Fatal(err)
				}
				ordered := append(slices.Sorted(maps.Keys(forward.BuiltIn)), "kept", "round", "nothing")
				want := map[string]string{}
				for _, one := range slices.Backward(ordered) {
					want[one] = said(backward, one)
				}
				for _, one := range ordered {
					if got := said(forward, one); got != want[one] {
						t.Errorf("%s of %q in %s, %s: %s, alone %s", one, member, window.Today.Format(time.DateOnly), name, got, want[one])
					}
				}
			}
		}
	}
}

// Whether a formula can be worked out at all, and one about what came in, must not need the records of
// everything else.
func TestOnlyWhatIsAskedForIsRead(t *testing.T) {
	h := read(t, records(), MonthOf(on(time.December, 22)))
	all := len(h.unread)
	for name, about := range h.BuiltIn {
		if unit, err := h.Unit(name); err != nil || unit != about.Unit {
			t.Errorf("%s counts %v, %v, want %v", name, unit, err, about.Unit)
		}
	}
	is(t, h, map[string]string{"savings_rate": "97583/1000", "cashflow_net": "292749/100"})
	if len(h.unread) != all || all == 0 {
		t.Errorf("%d of %d figures were left to read", len(h.unread), all)
	}
	if v, err := h.Value(healthScore); err == nil {
		t.Errorf("a health score of %v without a finished month", v)
	}
	if left := len(h.unread); left != all-len(engineenv.HealthVarNames)-1 {
		t.Errorf("the health score read %d of %d figures", all-left, all)
	}
	is(t, h, map[string]string{"net_worth": "370249/100"})
	if left := len(h.unread); left != all-len(engineenv.HealthVarNames)-1-len(balanceNames) {
		t.Errorf("net_worth read %d of %d figures, want only balances (%d)", all-len(engineenv.HealthVarNames)-1-left, all, len(balanceNames))
	}
	is(t, h, map[string]string{"accounts": "3"})
	if left := len(h.unread); left != 3 { // the limit and the spending of one budget, and what is left of all
		t.Errorf("%d figures of budgets are left to read", left)
	}
	is(t, h, map[string]string{"budget_food_percent": "2417/100"})
	if len(h.unread) != 0 {
		t.Errorf("%d figures were never read", len(h.unread))
	}
}
