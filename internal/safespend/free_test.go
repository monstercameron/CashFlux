// SPDX-License-Identifier: MIT

package safespend

import (
	"math"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
)

// The page and the formula "safe_to_spend" add up the same bills and goals.
func TestTheSameBillsAndGoalsAsTheFormula(t *testing.T) {
	day := func(m time.Month, d int) time.Time { return time.Date(2026, m, d, 0, 0, 0, 0, time.UTC) }
	for today, want := range map[time.Time]time.Time{
		day(3, 18).Add(22 * time.Hour): day(3, 31), day(3, 31): day(3, 31), day(2, 1): day(2, 28), day(12, 31): day(12, 31),
	} {
		if got := Until(today); !got.Equal(want) {
			t.Errorf("%s: %s", today, got)
		}
	}
	repeating := func(id, code string, due time.Time) domain.Recurring {
		return domain.Recurring{ID: id, Label: id, Amount: money.New(-1000, code), Cadence: domain.CadenceWeekly, NextDue: due}
	}
	recurring := []domain.Recurring{repeating("weekly", "USD", day(3, 20)), repeating("euro", "EUR", day(3, 31)), repeating("april", "USD", day(4, 1))}
	var due int64
	for _, bill := range Bills(nil, recurring, day(3, 18), day(4, 1)) {
		due += map[string]int64{"USD": 1, "EUR": 2}[bill.Amount.Currency] * bill.Amount.Amount
	}
	rates := currency.Rates{Base: "USD", Rates: map[string]float64{"EUR": 2}}
	if total, err := BillsDueBeforeChecked(nil, recurring, day(3, 18), day(4, 1), rates); err != nil || total != due || due != 3000 {
		t.Errorf("bills: %d and %d, %v", due, total, err)
	}
	goals := []domain.Goal{
		{ID: "plain", TargetAmount: money.New(12000, "USD"), CurrentAmount: money.New(0, "USD"), TargetDate: day(9, 18)},
		{ID: "euro", TargetAmount: money.New(12000, "EUR"), CurrentAmount: money.New(0, "EUR"), TargetDate: day(9, 18)},
		{ID: "archived", Archived: true, TargetAmount: money.New(12000, "USD"), CurrentAmount: money.New(0, "USD"), TargetDate: day(9, 18)},
		{ID: "no day", TargetAmount: money.New(12000, "USD"), CurrentAmount: money.New(0, "USD")},
	}
	amounts, err := SetAsides(goals, day(3, 18))
	if err != nil || !reflect.DeepEqual(amounts, []money.Money{money.New(2000, "USD"), money.New(2000, "EUR")}) {
		t.Errorf("goals: %v, %v", amounts, err)
	}
	if total, err := GoalContributionsProratedChecked(goals, day(3, 18), rates); err != nil || total != 6000 {
		t.Errorf("goals: %d, %v", total, err)
	}
	goals[0].CurrentAmount.Currency = "JPY"
	goals[0].CurrentAmount.Amount = 5
	if _, err := SetAsides(goals, day(3, 18)); err == nil {
		t.Error("a goal that cannot be worked out was left out without a word")
	}
}

// TestJudgeMatchesTheProvedModel compares with formal/lean/CashFlux/SafeSpend.lean, where it is
// proved that nothing is free to spend while bills or goals are uncovered.
func TestJudgeMatchesTheProvedModel(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("..", "..", "formal", "lean", "vectors", "verdicts.tsv"))
	if err != nil {
		t.Fatal(err)
	}
	seen := map[Verdict]int{}
	for line := range strings.Lines(string(raw)) {
		v := strings.Split(strings.TrimSuffix(line, "\n"), "\t")
		if len(v) != 6 {
			t.Fatalf("%q has %d fields", line, len(v))
		}
		var n [6]int64
		for _, i := range []int{0, 1, 2, 4, 5} {
			if n[i], err = strconv.ParseInt(v[i], 10, 64); err != nil {
				t.Fatal(err)
			}
		}
		verdict, left, lacking, err := Judge(n[0], n[1], n[2])
		if err != nil || string(verdict) != v[3] || left != n[4] || lacking != n[5] {
			t.Fatalf("%q: %s, %d, %d, %v", line, verdict, left, lacking, err)
		}
		seen[verdict]++
	}
	for _, verdict := range []Verdict{Free, Spent, GoalsShort, Short} {
		if seen[verdict] < 20 {
			t.Errorf("%s was compared only %d times", verdict, seen[verdict])
		}
	}
	for _, c := range [][3]int64{{math.MinInt64, 1, 0}, {math.MinInt64 + 1, 1, 1}, {math.MinInt64, 0, 0}} {
		if _, _, _, err := Judge(c[0], c[1], c[2]); err == nil {
			t.Errorf("%v does not fit and was not refused", c)
		}
	}
}
