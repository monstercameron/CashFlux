// SPDX-License-Identifier: MIT

package budgeting

import (
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/leanvectors"
	"github.com/monstercameron/CashFlux/internal/money"
)

// A budget for each week carries what is left into the next one. What each of five weeks spent, and what is left at
// its end, is what the proved model says, also when payments are dated ahead: CashFlux.CarryOver in formal/lean. The
// week itself and the chain that leads to it say the same.
func TestCarryingOverWithPaymentsDatedAhead(t *testing.T) {
	first := time.Date(2026, time.March, 1, 0, 0, 0, 0, time.UTC) // a Sunday
	rows := leanvectors.Lines(t, "carry-over.tsv")
	for i, line := range rows {
		var v []int64
		for _, field := range strings.Split(line, "\t") {
			n, err := strconv.ParseInt(field, 10, 64)
			if err != nil {
				t.Fatalf("line %d: %v", i+1, err)
			}
			v = append(v, n)
		}
		on := func(day int64) time.Time { return first.AddDate(0, 0, int(day)) }
		var transactions []domain.Transaction
		for j := range v[2] {
			transactions = append(transactions, domain.Transaction{ID: strconv.FormatInt(j, 10), AccountID: "a", CategoryID: "food", Date: on(v[3+2*j]),
				Amount: money.New(-v[4+2*j], "USD"), MoneyBack: v[4+2*j] < 0})
		}
		budget := domain.Budget{ID: "food", CategoryID: "food", Period: domain.PeriodWeekly, Limit: money.New(v[0], "USD"), Rollover: true, RolloverStart: first, EffectiveFrom: first}
		for week := range int64(5) {
			start := on(7 * week)
			view := EvaluateViewBudget(budget, ViewInput{
				Period:       ResolveViewPeriod(start, on(7*week+7), on(v[1]).Add(12*time.Hour), time.Sunday, time.Time{}),
				Transactions: transactions, Categories: []domain.Category{{ID: "food", Kind: domain.KindExpense}},
				Rates: currency.Rates{Base: "USD"}, Base: "USD",
			})
			if view.Error != nil {
				t.Fatalf("line %d: %v", i+1, view.Error)
			}
			spent, left := money.New(v[13+2*week], "USD"), money.New(v[14+2*week], "USD")
			chain := view.Rollover.Current
			if view.Status.Spent != spent || chain.Spend != spent || view.Status.Remaining != left || chain.CarryOut != left {
				t.Fatalf("line %d (%s), week %d: spent %v and %v in the chain, left %v and %v, want %v and %v", i+1, line, week, view.Status.Spent, chain.Spend, view.Status.Remaining, chain.CarryOut, spent, left)
			}
		}
	}
	if len(rows) < 300 {
		t.Errorf("only %d lines", len(rows))
	}
}

// CountedUntil ends a period that runs after today, one that is over at its end, and one that has not begun before
// it starts.
func TestCountedUntil(t *testing.T) {
	on := func(m time.Month, day int) time.Time { return time.Date(2026, m, day, 0, 0, 0, 0, time.UTC) }
	start, end := on(time.March, 1), on(time.April, 1)
	for name, test := range map[string]struct{ now, want time.Time }{
		"no clock":             {time.Time{}, end},
		"it runs":              {on(time.March, 18).Add(23 * time.Hour), on(time.March, 19)},
		"its last day":         {on(time.March, 31), end},
		"it is over":           {on(time.April, 1), end},
		"it begins tomorrow":   {on(time.February, 28), start},
		"it begins next month": {on(time.January, 5), start},
	} {
		if got := CountedUntil(start, end, test.now); !got.Equal(test.want) {
			t.Errorf("%s: until %v, want %v", name, got, test.want)
		}
	}
}
