// SPDX-License-Identifier: MIT

package smoothing

import (
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
)

func rec(cadence domain.RecurringCadence, minor int64, next time.Time, smooth bool) domain.Recurring {
	return domain.Recurring{
		ID:                "r1",
		Label:             "Insurance",
		Amount:            money.New(minor, "USD"),
		Cadence:           cadence,
		NextDue:           next,
		SmoothIntoBudgets: smooth,
	}
}

func date(y int, m time.Month, d int) time.Time {
	return time.Date(y, m, d, 0, 0, 0, 0, time.UTC)
}

// The figures come from formal/lean/generate/Budgets.lean, whose definitions are the ones the
// properties are proved about.
func TestSetAsideMatchesTheProvedModel(t *testing.T) {
	raw, err := os.ReadFile("../../formal/lean/vectors/set-aside.tsv")
	if err != nil {
		t.Fatal(err)
	}
	count := 0
	for line := range strings.Lines(string(raw)) {
		v := strings.FieldsFunc(strings.TrimSpace(line), func(r rune) bool { return r == '\t' || r == ',' })
		numbers := make([]int64, len(v))
		for i := range v {
			if numbers[i], err = strconv.ParseInt(v[i], 10, 64); err != nil {
				t.Fatal(err)
			}
		}
		parts := numbers[1:]
		cadence := map[int]domain.RecurringCadence{3: domain.CadenceQuarterly, 12: domain.CadenceYearly}[len(parts)]
		for i := range 24 {
			start := date(2027, time.January, 1).AddDate(0, i, 0)
			got, err := SetAside(money.New(numbers[0], "USD"), cadence, start, start.AddDate(0, 1, 0))
			if want := money.New(parts[i%len(parts)], "USD"); err != nil || got != want {
				t.Fatalf("%d, %s, %s: %v, %v, want %v", numbers[0], cadence, start.Format(time.DateOnly), got, err, want)
			}
		}
		count++
	}
	if count < 1000 {
		t.Fatalf("only %d amounts", count)
	}
}

// Weeks, pay cycles and months all put aside the whole bill by the time it is due again.
func TestSetAsideAddsUp(t *testing.T) {
	for _, tt := range []struct {
		amount  int64
		cadence domain.RecurringCadence
		cycle   int
	}{{120000, domain.CadenceYearly, 12}, {10001, domain.CadenceYearly, 12}, {100, domain.CadenceQuarterly, 3}, {1, domain.CadenceYearly, 12}, {1<<63 - 1, domain.CadenceYearly, 12}} {
		for _, days := range []int{1, 7, 14, 31, 100} {
			start := date(2027, time.February, 1)
			end := start.AddDate(0, tt.cycle, 0)
			total := money.Zero("USD")
			for from := start; from.Before(end); from = from.AddDate(0, 0, days) {
				to := from.AddDate(0, 0, days)
				if to.After(end) {
					to = end
				}
				part, err := SetAside(money.New(tt.amount, "USD"), tt.cadence, from, to)
				if err != nil || part.IsNegative() {
					t.Fatalf("%v, %v", part, err)
				}
				if total, err = total.Add(part); err != nil {
					t.Fatal(err)
				}
			}
			if total.Amount != tt.amount {
				t.Errorf("%d in steps of %d days: put %d aside", tt.amount, days, total.Amount)
			}
		}
	}
}

// Budget months that start on the 11th differ by what February's length makes of a day, and still
// nothing is lost between them: together they are what the whole stretch sets aside.
func TestSetAsideLosesNothingBetweenPeriods(t *testing.T) {
	bill := money.New(10001, "USD")
	start := date(2027, time.February, 11)
	total := money.Zero("USD")
	for i := range 48 {
		part, err := SetAside(bill, domain.CadenceYearly, start.AddDate(0, i, 0), start.AddDate(0, i+1, 0))
		if err != nil || part.Amount < 780 || part.Amount > 890 {
			t.Fatalf("month %d: %v, %v", i, part, err)
		}
		if total, err = total.Add(part); err != nil {
			t.Fatal(err)
		}
	}
	whole, err := SetAside(bill, domain.CadenceYearly, start, start.AddDate(4, 0, 0))
	if err != nil || total != whole || whole.Amount != 4*bill.Amount {
		t.Errorf("months add up to %v, four years are %v, %v", total, whole, err)
	}
}

func TestSetAsideOutsideOfItsRange(t *testing.T) {
	start := date(2027, time.March, 1)
	for _, c := range []domain.RecurringCadence{domain.CadenceMonthly, domain.CadenceWeekly, ""} {
		if got, err := SetAside(money.New(500, "EUR"), c, start, start.AddDate(1, 0, 0)); err != nil || got != money.Zero("EUR") {
			t.Errorf("%s: %v, %v", c, got, err)
		}
	}
	if got, err := SetAside(money.New(500, "EUR"), domain.CadenceYearly, start, start); err != nil || got != money.Zero("EUR") {
		t.Errorf("no days: %v, %v", got, err)
	}
	if got, err := SetAside(money.New(1<<62, "EUR"), domain.CadenceYearly, start, start.AddDate(3, 0, 0)); err == nil {
		t.Errorf("wrapped around to %v", got)
	}
}

func TestSmooths(t *testing.T) {
	tests := []struct {
		cadence domain.RecurringCadence
		flag    bool
		want    bool
	}{
		{domain.CadenceYearly, true, true},
		{domain.CadenceQuarterly, true, true},
		{domain.CadenceMonthly, true, false},
		{domain.CadenceWeekly, true, false},
		{domain.CadenceYearly, false, false},
	}
	for _, tt := range tests {
		r := rec(tt.cadence, -60000, date(2026, 6, 1), tt.flag)
		if got := r.Smooths(); got != tt.want {
			t.Errorf("Smooths(%s,%v) = %v, want %v", tt.cadence, tt.flag, got, tt.want)
		}
	}
}

func TestOccurrencesIn(t *testing.T) {
	// Yearly bill due 2026-06-15.
	r := rec(domain.CadenceYearly, -60000, date(2026, 6, 15), true)

	tests := []struct {
		name       string
		start, end time.Time
		want       int
	}{
		{"landing month June", date(2026, 6, 1), date(2026, 7, 1), 1},
		{"off month July", date(2026, 7, 1), date(2026, 8, 1), 0},
		{"off month May (before NextDue, prior year)", date(2026, 5, 1), date(2026, 6, 1), 0},
		{"prior-year landing (June 2025 via backward walk)", date(2025, 6, 1), date(2025, 7, 1), 1},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := len(OccurrencesIn(r, tt.start, tt.end))
			if got != tt.want {
				t.Errorf("OccurrencesIn = %d, want %d", got, tt.want)
			}
		})
	}
}

func TestOccurrencesInMonthly(t *testing.T) {
	// A monthly bill due on the 5th; a full year window should yield 12.
	r := rec(domain.CadenceMonthly, -5000, date(2026, 6, 5), false)
	got := len(OccurrencesIn(r, date(2026, 1, 1), date(2027, 1, 1)))
	if got != 12 {
		t.Errorf("monthly occurrences in a year = %d, want 12", got)
	}
}

func TestLandsIn(t *testing.T) {
	r := rec(domain.CadenceYearly, -60000, date(2026, 6, 15), true)
	if !LandsIn(r, date(2026, 6, 1), date(2026, 7, 1)) {
		t.Error("expected June to be the landing month")
	}
	if LandsIn(r, date(2026, 7, 1), date(2026, 8, 1)) {
		t.Error("July is an off month, should not land")
	}
	// Non-smoothed recurring never "lands" for smoothing purposes.
	off := rec(domain.CadenceYearly, -60000, date(2026, 6, 15), false)
	if LandsIn(off, date(2026, 6, 1), date(2026, 7, 1)) {
		t.Error("non-smoothed recurring must not land")
	}
}

func TestSmoothingGoalHelpers(t *testing.T) {
	managed := domain.Goal{
		ID:     "g1",
		Name:   "Set aside for Insurance",
		Custom: map[string]any{GoalCustomKey: "r1"},
	}
	plain := domain.Goal{ID: "g2", Name: "Vacation"}

	if !IsSmoothingGoal(managed) {
		t.Error("managed goal should be recognised as a smoothing goal")
	}
	if IsSmoothingGoal(plain) {
		t.Error("plain goal should not be a smoothing goal")
	}
	if got := SmoothingRecurringID(managed); got != "r1" {
		t.Errorf("SmoothingRecurringID = %q, want r1", got)
	}
	goals := []domain.Goal{plain, managed}
	if g, ok := SmoothingGoalFor(goals, "r1"); !ok || g.ID != "g1" {
		t.Errorf("SmoothingGoalFor(r1) = %+v, %v", g, ok)
	}
	// Delete-dissolves scenario: once the goal is removed, the lookup fails.
	if _, ok := SmoothingGoalFor([]domain.Goal{plain}, "r1"); ok {
		t.Error("after dissolving, no smoothing goal should be found")
	}
}
