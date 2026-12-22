// SPDX-License-Identifier: MIT

package healthscore

import (
	"fmt"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
)

// values writes the stops of the trials down, with the good one in brackets.
func values(trials []Trial) string {
	out := ""
	for _, trial := range trials {
		out += trial.Key + ":"
		for i, stop := range trial.Stops {
			if i > 0 && i == trial.Good {
				out += fmt.Sprintf(" [%d]", stop.Value)
			} else {
				out += fmt.Sprintf(" %d", stop.Value)
			}
		}
		out += "\n"
	}
	return out
}

func TestTrials(t *testing.T) {
	accounts := []domain.Account{bank(0), owing("car", domain.TypeLoan, 9000, 1500, 0), owing("visa", domain.TypeCreditCard, 1300, 50, 2000)}
	r := household(accounts, append(months(4000, 3600), entry("bank", on(2026, time.July, 1), 10500))...)
	r.Budgets = []domain.Budget{budget("a", 1), budget("b", 50000), budget("c", 50000)}
	r.View.Transactions = append(r.View.Transactions, entry("bank", on(2026, 12, 10), -400))
	m := MeasureOn(r, today, false)
	want := "savings: 10 11 12 13 14 15 16 17 18 19 [20]\n" +
		"emergency: 31 35 40 45 50 55 60\n" +
		"debt: 39 [36] 33 30 27 24 21 18 15\n" +
		"budget: 2 [3]\n" +
		"utilization: 65 60 55 50 45 40 35 [30] 25 20 15 10\n"
	if got := values(Trials(m, true)); got != want {
		t.Errorf("got\n%swant\n%s", got, want)
	}

	// Net worth can only grow from above zero, and many budgets are kept several at a time.
	r = household([]domain.Account{bank(9999)}, append(months(1000, 900), entry("bank", on(2026, time.June, 1), 1))...)
	r.View.Transactions = append(r.View.Transactions, entry("bank", today, -30))
	for i := range 30 {
		r.Budgets = append(r.Budgets, budget(fmt.Sprint(i), 1))
	}
	want = "savings: 10 11 12 13 14 15 16 17 18 19 [20]\n" +
		"budget: 0 3 6 9 12 15 18 21 24 27 [30]\n" +
		"nw-trend: 27 30 40 [50] 60 70 80 90 100\n"
	if got := values(Trials(MeasureOn(r, today, false), true)); got != want {
		t.Errorf("got\n%swant\n%s", got, want)
	}

	if got := Trials(MeasureOn(household([]domain.Account{bank(10)}), today, false), true); got != nil {
		t.Errorf("trials without a score: %v", got)
	}
}
