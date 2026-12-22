// SPDX-License-Identifier: MIT

package recurringview

import (
	"os"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
)

// The figures come from formal/lean/generate/Recurring.lean, whose definitions are the ones the
// properties are proved about.
func TestWorthMatchesTheProvedModel(t *testing.T) {
	raw, err := os.ReadFile("../../formal/lean/vectors/regular.tsv")
	if err != nil {
		t.Fatal(err)
	}
	cadences := map[int64]domain.RecurringCadence{365: domain.CadenceDaily, 52: domain.CadenceWeekly, 26: domain.CadenceBiweekly,
		24: domain.CadenceSemimonthly, 12: domain.CadenceMonthly, 4: domain.CadenceQuarterly, 1: domain.CadenceYearly}
	lines := strings.Fields(string(raw))
	if len(lines) < 4000 || len(lines)%4 != 0 {
		t.Fatalf("%d numbers", len(lines))
	}
	for i := 0; i < len(lines); i += 4 {
		var v [4]int64
		for j := range v {
			if v[j], err = strconv.ParseInt(lines[i+j], 10, 64); err != nil {
				t.Fatal(err)
			}
		}
		year, err := Yearly(money.New(v[0], "USD"), cadences[v[1]])
		if err != nil || year != money.New(v[2], "USD") {
			t.Fatalf("%d, %d times a year: %v, %v, want %d", v[0], v[1], year, err, v[2])
		}
		if month, err := Monthly(year); err != nil || month != money.New(v[3], "USD") {
			t.Fatalf("%v a year is %v a month, %v, want %d", year, month, err, v[3])
		}
	}
}

func TestWorthRefusesWhatHasNoAnswer(t *testing.T) {
	if got, err := Yearly(money.New(1<<62, "USD"), domain.CadenceYearly); err != nil || got.Amount != 1<<62 {
		t.Errorf("%v, %v", got, err)
	}
	if got, err := Yearly(money.New(1<<62, "USD"), domain.CadenceMonthly); err == nil {
		t.Errorf("wrapped around to %v", got)
	}
	if got, err := Yearly(money.New(1, "USD"), "sometimes"); err != nil || got.Amount != 12 {
		t.Errorf("an unknown cadence counts as monthly, like its due dates: %v, %v", got, err)
	}
}

func TestPercent(t *testing.T) {
	for _, tt := range []struct {
		part, whole int64
		want        int
	}{{1, 3, 33}, {2, 3, 67}, {-1, 2, 50}, {1, 200, 1}, {0, 5, 0}, {5, 0, 0}, {5, 5, 100}, {-1 << 62, 1 << 62, 100}} {
		if got, err := Percent(tt.part, tt.whole); err != nil || got != tt.want {
			t.Errorf("%d of %d = %d, %v, want %d", tt.part, tt.whole, got, err, tt.want)
		}
	}
}

func TestBalancesMatchTheProvedModel(t *testing.T) {
	raw, err := os.ReadFile("../../formal/lean/vectors/forecast.tsv")
	if err != nil {
		t.Fatal(err)
	}
	amount := func(s string) money.Money {
		n, err := strconv.ParseInt(s, 10, 64)
		if err != nil {
			t.Fatal(err)
		}
		return money.New(n, "USD")
	}
	count := 0
	for line := range strings.Lines(string(raw)) {
		v := strings.Split(strings.TrimRight(line, "\r\n"), "\t")
		var days [][]money.Money
		for _, moves := range strings.Split(strings.TrimSuffix(v[1], ";"), ";") {
			var day []money.Money
			for _, move := range strings.FieldsFunc(moves, func(r rune) bool { return r == ',' }) {
				day = append(day, amount(move))
			}
			days = append(days, day)
		}
		var want []money.Money
		for _, balance := range strings.Split(v[2], ",") {
			want = append(want, amount(balance))
		}
		got, low, err := Balances(amount(v[0]), days)
		if err != nil || !slices.Equal(got, want) || got[low] != amount(v[3]) || slices.Index(got, amount(v[3])) != low {
			t.Fatalf("%sgot %v, lowest %d, %v", line, got, low, err)
		}
		count++
	}
	if count < 1000 {
		t.Fatalf("only %d forecasts", count)
	}
	if got, _, err := Balances(money.New(1<<62, "USD"), [][]money.Money{{money.New(1<<62, "USD")}}); err == nil {
		t.Errorf("wrapped around to %v", got)
	}
}
