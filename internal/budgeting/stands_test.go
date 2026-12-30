// SPDX-License-Identifier: MIT

package budgeting

import (
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/leanvectors"
	"github.com/monstercameron/CashFlux/internal/money"
)

func vectorNumbers(t *testing.T, name string) [][]int64 {
	t.Helper()
	var out [][]int64
	for i, line := range leanvectors.Lines(t, name) {
		var row []int64
		for _, field := range strings.Split(line, "\t") {
			n, err := strconv.ParseInt(field, 10, 64)
			if err != nil {
				t.Fatalf("%s line %d: %v", name, i+1, err)
			}
			row = append(row, n)
		}
		out = append(out, row)
	}
	return out
}

// What is gone of a budget, what is left and whether it is over are what the proved model says, and asking twice
// changes nothing: CashFlux.Gone in formal/lean.
func TestStandsIsTheProvedModel(t *testing.T) {
	usd := func(minor int64) money.Money { return money.New(minor, "USD") }
	rows := vectorNumbers(t, "gone.tsv")
	for i, v := range rows {
		status := Status{Limit: usd(v[0]), Spent: usd(v[1]), Remaining: usd(v[0] - v[1]), Percent: PercentSpent(usd(v[1]), usd(v[0])),
			Committed: CommittedResult{PaidByTransfer: usd(v[2]), SetAside: usd(v[3])}}
		status.State = classify(status.Spent, status.Limit, DefaultNearThreshold)
		got := status.Stands()
		if got.Spent != usd(v[4]) || got.Remaining != usd(v[5]) || (got.State == StateOver) != (v[6] == 1) || got.Percent != PercentSpent(usd(v[4]), usd(v[0])) {
			t.Fatalf("line %d %v: spent %v, left %v, %s, %d%%", i+1, v, got.Spent, got.Remaining, got.State, got.Percent)
		}
		if want := classify(got.Spent, got.Limit, DefaultNearThreshold); got.State != want {
			t.Errorf("line %d %v: %s, want %s as for a budget that spent it all", i+1, v, got.State, want)
		}
		if again := got.Stands(); again.Spent != got.Spent || again.Remaining != got.Remaining || again.State != got.State || again.Percent != got.Percent {
			t.Errorf("line %d %v: the second time says %+v", i+1, v, again)
		}
	}
	if len(rows) < 300 {
		t.Errorf("only %d lines", len(rows))
	}
}

// A saving budget, one that only keeps track, and one whose bills are not known stay as they are.
func TestStandsLeavesOtherBudgetsAlone(t *testing.T) {
	usd := func(minor int64) money.Money { return money.New(minor, "USD") }
	for name, change := range map[string]func(*Status){
		"saving":            func(s *Status) { s.Budget.Direction = domain.DirectionSave },
		"only keeps track":  func(s *Status) { s.Budget.TrackingOnly = true },
		"nothing else gone": func(s *Status) { s.Committed = CommittedResult{} },
		"another currency":  func(s *Status) { s.Committed.PaidByTransfer = money.New(5, "EUR") },
	} {
		status := Status{Limit: usd(1000), Spent: usd(200), Remaining: usd(800), Percent: 20, State: StateOK, Committed: CommittedResult{PaidByTransfer: usd(900)}}
		change(&status)
		if got := status.Stands(); got.Spent != usd(200) || got.Remaining != usd(800) || got.Percent != 20 || got.State != StateOK {
			t.Errorf("%s: %+v", name, got)
		}
	}
}

// A yearly bill is spread over the months of 2026 and paid in one of them. What is gone of each month, and of a
// year that is over with the bill once in it, is what the proved model says, for one budget and for all as one.
func TestAYearHasAYearlyBillOnce(t *testing.T) {
	usd := func(minor int64) money.Money { return money.New(minor, "USD") }
	month := func(k int) time.Time { return time.Date(2026, time.Month(k+1), 1, 0, 0, 0, 0, time.UTC) }
	budget := domain.Budget{ID: "ins", Name: "Insurance", CategoryID: "ins", CategoryIDs: []string{"ins"}, Period: domain.PeriodMonthly, Limit: usd(20000)}
	rates := currency.Rates{Base: "USD"}
	rows := vectorNumbers(t, "gone-year.tsv")
	for i, v := range rows {
		bill, due, now := v[0], int(v[1]), month(int(v[2])).Add(12*time.Hour)
		recurring := []domain.Recurring{{ID: "b", Label: "Insurance", Amount: usd(-bill), Cadence: domain.CadenceYearly, NextDue: month(due).AddDate(0, 0, 9), CategoryID: "ins", SmoothIntoBudgets: true}}
		transactions := []domain.Transaction{{ID: "bill", AccountID: "a", CategoryID: "ins", Date: month(due).AddDate(0, 0, 9), Amount: usd(-bill)}}
		for k, other := range v[3:15] {
			transactions = append(transactions, domain.Transaction{ID: strconv.Itoa(k), AccountID: "a", CategoryID: "ins", Date: month(k).AddDate(0, 0, 4), Amount: usd(-other)})
		}
		var year int64
		for k, want := range v[15:] {
			start, end := month(k), month(k+1)
			posted := transactionsInPeriod(transactions, start, end)
			spent := v[3+k]
			if k == due {
				spent += bill
			}
			also, err := AlsoGone(budget, recurring, posted, Known{}, start, end, now, "USD", rates)
			if err != nil {
				t.Fatalf("line %d: %v", i+1, err)
			}
			together, err := AlsoGoneTogether([]domain.Budget{budget, budget}, recurring, posted, posted, Known{}, start, end, now, "USD", rates)
			if err != nil {
				t.Fatalf("line %d: %v", i+1, err)
			}
			if spent+also.Amount != want || together != also {
				t.Fatalf("line %d, month %d: gone %d, and as one %v more, want %d", i+1, k+1, spent+also.Amount, together, want)
			}
			year += want
		}
		others := slices.Clone(v[3:15])
		for _, other := range others {
			year -= other
		}
		if v[2] == 12 && year != bill {
			t.Errorf("line %d: the year has %d of the bill of %d", i+1, year, bill)
		}
	}
	if len(rows) < 60 {
		t.Errorf("only %d lines", len(rows))
	}
}
