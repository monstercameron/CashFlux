// SPDX-License-Identifier: MIT

package cashflow

import (
	"bufio"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/monstercameron/CashFlux/internal/money"
)

func TestCashflowMatchesTheProvedModel(t *testing.T) {
	file, err := os.Open(filepath.Join("..", "..", "formal", "lean", "vectors", "runway.tsv"))
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()

	checkedCov, checkedDaily := 0, 0
	for scanner := bufio.NewScanner(file); scanner.Scan(); {
		fields := strings.Split(strings.TrimRight(scanner.Text(), "\r"), "\t")
		if len(fields) != 12 {
			t.Fatalf("runway.tsv line has %d fields, want 12", len(fields))
		}
		var v [12]int64
		for i, f := range fields {
			v[i], err = strconv.ParseInt(f, 10, 64)
			if err != nil {
				t.Fatal(err)
			}
		}
		switch v[0] {
		case 1:
			cash, cost := v[1], v[2]
			m1, m2, m3 := v[3], v[4], v[5]
			wantTenths, wantAvg := v[6], v[7]

			gotTenths, known, err := MonthsCovered(money.New(cash, "USD"), money.New(cost, "USD"))
			if err != nil || !known || gotTenths != wantTenths {
				t.Fatalf("MonthsCovered(%d, %d) = (%d, %v, %v), want (%d, true, nil)",
					cash, cost, gotTenths, known, err, wantTenths)
			}
			flows := []MonthFlow{
				{Income: money.New(m1, "USD"), Spending: money.New(m1, "USD"), Cost: money.New(m1, "USD")},
				{Income: money.New(m2, "USD"), Spending: money.New(m2, "USD"), Cost: money.New(m2, "USD")},
				{Income: money.New(m3, "USD"), Spending: money.New(m3, "USD"), Cost: money.New(m3, "USD")},
			}
			avg, err := AverageMonths(flows, nil, PaidOff{Total: money.Zero("USD")}, "USD")
			if err != nil || avg.Income.Amount != wantAvg || avg.Spending.Amount != wantAvg || avg.Cost.Amount != wantAvg {
				t.Fatalf("AverageMonths([%d,%d,%d]) = (%+v, %v), want %d", m1, m2, m3, avg, err, wantAvg)
			}
			checkedCov++
		case 2:
			start, buffer := v[1], v[2]
			events := []Event{
				{Day: 0, Amount: v[3]},
				{Day: 1, Amount: v[4]},
				{Day: 2, Amount: v[5]},
				{Day: 3, Amount: v[6]},
			}
			wantEnd, wantMin, wantMinDay, wantBreachDay, wantShortfall := v[7], v[8], int(v[9]), int(v[10]), v[11]
			proj, err := DailyBalancesChecked(start, events, 4, buffer)
			if err != nil {
				t.Fatalf("DailyBalancesChecked: %v", err)
			}
			gotEnd := proj.Daily[len(proj.Daily)-1].Balance
			if gotEnd != wantEnd || proj.MinBalance != wantMin || proj.MinDay != wantMinDay ||
				proj.BreachDay != wantBreachDay || proj.BreachShortfall != wantShortfall {
				t.Fatalf("DailyBalancesChecked(start=%d, buf=%d, deltas=[%d,%d,%d,%d]) = (end=%d min=%d minDay=%d breach=%d short=%d), want (%d %d %d %d %d)",
					start, buffer, v[3], v[4], v[5], v[6],
					gotEnd, proj.MinBalance, proj.MinDay, proj.BreachDay, proj.BreachShortfall,
					wantEnd, wantMin, wantMinDay, wantBreachDay, wantShortfall)
			}
			checkedDaily++
		}
	}
	if checkedCov < 400 || checkedDaily < 400 {
		t.Fatalf("checked only %d coverage and %d daily vectors, want >= 400 each", checkedCov, checkedDaily)
	}
}
