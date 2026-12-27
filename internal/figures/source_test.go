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

// leftToRead are the names of the figures that were not read from the records yet.
func leftToRead(h *Household) []string {
	return slices.DeleteFunc(slices.Sorted(maps.Keys(h.unread.of)), func(name string) bool { _, left := h.unread.find(name); return !left })
}

// Whether a formula can be worked out at all, and one about what came in, must not need the records of
// everything else.
func TestOnlyWhatIsAskedForIsRead(t *testing.T) {
	h := read(t, records(), MonthOf(on(time.December, 22)))
	all := len(leftToRead(h))
	for name, about := range h.BuiltIn {
		if unit, err := h.Unit(name); err != nil || unit != about.Unit {
			t.Errorf("%s counts %v, %v, want %v", name, unit, err, about.Unit)
		}
	}
	is(t, h, map[string]string{"savings_rate": "97583/1000", "cashflow_net": "292749/100"})
	if len(leftToRead(h)) != all || all == 0 {
		t.Errorf("%d of %d figures were left to read", len(leftToRead(h)), all)
	}
	if v, err := h.Value(healthScore); err == nil {
		t.Errorf("a health score of %v without a finished month", v)
	}
	// Each figure reads its own group and no other. The first is the score, asked for above.
	groups := []struct {
		asked string
		count int
	}{
		{healthScore, len(engineenv.HealthVarNames) + 1 - len(engineenv.TypicalVarNames)},
		{engineenv.TypicalVarNames[0], len(engineenv.TypicalVarNames)},
		{"net_worth", len(balanceNames)},
		{"liquid_cash", 1},
		{"idle_cash", 8},
		{"cash_runway_days", 1},
		{engineenv.BillsSmartVarNames[0], len(engineenv.BillsSmartVarNames)},
		{engineenv.ReportsVarNames[len(engineenv.ReportsVarNames)-1], 6},     // the others are of what came in and was spent
		{engineenv.NetWorthVarNames[0], len(engineenv.NetWorthVarNames) - 1}, // debt_to_asset_pct is read with net_worth
		{engineenv.CreditVarNames[0], len(engineenv.CreditVarNames) + 1},     // and the estimate of the score
		{engineenv.AssistantVarNames[0], len(engineenv.AssistantVarNames)},
		{"budget_food_percent", 3}, // the limit and the spending of one budget, and what is left of all
	}
	left := all
	for _, g := range groups {
		_, _ = h.Value(g.asked) // One without a value was read too.
		read := left - len(leftToRead(h))
		if left = len(leftToRead(h)); read != g.count {
			t.Errorf("%s read %d figures, want %d", g.asked, read, g.count)
		}
	}
	is(t, h, map[string]string{"accounts": "3", "net_worth": "370249/100"})
	if len(leftToRead(h)) != 0 {
		t.Errorf("%d figures were never read: %v", len(leftToRead(h)), leftToRead(h))
	}
}
