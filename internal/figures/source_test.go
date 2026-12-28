// SPDX-License-Identifier: MIT

package figures

import (
	"fmt"
	"maps"
	"slices"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/budgeting"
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
		{"idle_cash", 9},
		{"cash_runway_days", 1},
		{engineenv.BillsSmartVarNames[0], len(engineenv.BillsSmartVarNames)},
		{"report_avg_expense", len(reportNames)},
		{engineenv.ReportsVarNames[len(engineenv.ReportsVarNames)-1], 2},     // burn and runway; the rest come from lookback
		{engineenv.NetWorthVarNames[0], len(engineenv.NetWorthVarNames) - 1}, // debt_to_asset_pct is read with net_worth
		{engineenv.CreditVarNames[0], len(engineenv.CreditVarNames) + 2},     // and the estimate of the score, and the used part of the limits
		{"assistant_spend_mtd", len(assistantFlowNames)},
		{"assistant_highlights", 1},
		{"budget_food_percent", 5}, // the limit and the spending of one budget and of the everyday amount, and what is left of all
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

func TestRecordsLedgerReusesPrebuiltWithoutCopy(t *testing.T) {
	plain, unrated := records(), records()
	unrated.Data.Rates.Rates = map[string]money.Rate{}
	w := MonthOf(on(time.December, 22))
	for name, base := range map[string]Records{"plain": plain, "unrated": unrated} {
		withLedger := base
		withLedger.Data.Ledger = budgeting.NewNettedLedgerWithLater(base.Data.Transactions, base.Links)
		for _, member := range []string{"", "ann", "bob"} {
			open := func(r Records) *Household {
				var s *Source
				var err error
				if member == "" {
					s, err = Open(r)
				} else {
					s, err = OpenFor(r, member)
				}
				if err != nil {
					t.Fatal(err)
				}
				h, err := s.In(w)
				if err != nil {
					t.Fatal(err)
				}
				return h
			}
			want, got := open(base), open(withLedger)
			for _, fig := range slices.Sorted(maps.Keys(want.BuiltIn)) {
				if g, w := said(got, fig), said(want, fig); g != w {
					t.Errorf("%s member=%q %s: got %s, want %s", name, member, fig, g, w)
				}
			}
		}
	}
	txns := make([]domain.Transaction, 3000)
	for i := range txns {
		txns[i] = domain.Transaction{ID: fmt.Sprintf("t-%d", i), AccountID: "chk", Date: on(time.December, 1), Amount: money.New(-1000, "USD")}
	}
	prebuilt := Records{Data: engineenv.Data{Transactions: txns, Ledger: budgeting.NewNettedLedger(txns)}}
	if allocs := testing.AllocsPerRun(5, func() {
		got := prebuilt.ledger()
		if len(got) != 3000 {
			t.Fatalf("len=%d", len(got))
		}
	}); allocs != 0 {
		t.Fatalf("Records.ledger() allocated %.0f times when Data.Ledger was prebuilt, want 0", allocs)
	}
}
