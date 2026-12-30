// SPDX-License-Identifier: MIT

package safespend

import (
	"fmt"
	"strconv"
	"strings"
	"testing"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/goalplan"
	"github.com/monstercameron/CashFlux/internal/leanvectors"
	"github.com/monstercameron/CashFlux/internal/money"
)

// TestWhatGoalsForADebtFindMatchesTheProvedModel compares what the goals for one debt need this month, ask for
// later and find in all months after this one with formal/lean/CashFlux/DebtRest.lean, from the debt, its bill, the
// transfers that were decided on and the goals.
func TestWhatGoalsForADebtFindMatchesTheProvedModel(t *testing.T) {
	lines := leanvectors.Lines(t, "debt-rest.tsv")
	for i, line := range lines {
		cells := strings.Split(line, "\t")
		if len(cells) != 6 {
			t.Fatalf("line %d has %d columns", i+1, len(cells))
		}
		number := func(cell string) int64 {
			n, err := strconv.ParseInt(cell, 10, 64)
			if err != nil {
				t.Fatalf("line %d: %v", i+1, err)
			}
			return n
		}
		h := owingCar(number(cells[1]))
		h.Rates = currency.Rates{Base: "USD", Rates: currency.Quotes(map[string]float64{"EUR": 2})}
		h.Accounts[len(h.Accounts)-1].OpeningBalance = usd(-number(cells[0]))
		if cells[2] != "-" {
			for n, text := range strings.Split(cells[2], ";") {
				kind, amount, _ := strings.Cut(text, ":")
				e := entry(fmt.Sprint("e", n), "checking", "car", number(amount))
				switch kind {
				case "1":
					arrives := money.New(number(amount), "EUR")
					e.Arrives = &arrives
				case "2":
					e.Amount = in("CHF", number(amount))
				case "3":
					e.FromID = ""
				}
				h.Earmarks = append(h.Earmarks, e)
			}
		}
		h.Goals = nil
		for n, part := range strings.Split(cells[3], ",") {
			goal := carGoal(fmt.Sprint("goal", n))
			goal.TargetAmount, goal.MonthlyContribution = usd(number(cells[0])), usd(number(part))
			h.Goals = append(h.Goals, goal)
		}
		owed, err := h.Owed()
		if err == nil {
			owed.Each, err = h.EachMonth()
		}
		if err != nil {
			t.Fatalf("line %d: %v", i+1, err)
		}
		all, err := h.Saving(owed)
		if err != nil {
			t.Fatalf("line %d: %v", i+1, err)
		}
		if due := number(cells[4]); all[0].Due != usd(due) {
			t.Errorf("line %d: %v go to the debt anyway, want %d", i+1, all[0].Due, due)
		}
		ahead, err := goalplan.Ahead(all, h.Rates, h.Today, 1201)
		if err != nil {
			t.Fatalf("line %d: %v", i+1, err)
		}
		var got []string
		for _, g := range all {
			rest := int64(0)
			for _, asks := range ahead[g.ID][1:] {
				rest += asks
			}
			got = append(got, fmt.Sprintf("%d:%d:%d", g.Needs.Amount, g.Next().Amount, rest))
		}
		if strings.Join(got, ",") != cells[5] {
			t.Errorf("line %d: owed %s, bill %s, transfers %s, parts %s: got %v, want %s", i+1, cells[0], cells[1], cells[2], cells[3], got, cells[5])
		}
	}
	if len(lines) < 100 {
		t.Errorf("only %d lines", len(lines))
	}
}
