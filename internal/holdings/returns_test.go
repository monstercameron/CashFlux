// SPDX-License-Identifier: MIT

package holdings

import (
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/quantity"
)

// Paying in is not a gain (#627): $10,000, and $1,000 more on the first of each month.
func TestPayingInIsNoGain(t *testing.T) {
	worths := []Worth{{day(2026, 6, 22), 1000000}}
	var flows []Flow
	for i := range 6 {
		on := day(2026, 7+i, 1)
		flows = append(flows, Flow{on, 100000})
		worths = append(worths, Worth{on, 1000000 + int64(i+1)*100000})
	}
	worths = append(worths, Worth{day(2026, 12, 22), 1600000})
	if got, ok, err := TimeWeighted(worths, flows); err != nil || !ok || got != 0 {
		t.Errorf("grew by %d, %v, %v; want 0", got, ok, err)
	}
	if got, ok := MoneyWeighted(worths[0], worths[len(worths)-1], flows); !ok || got != 0 {
		t.Errorf("returned %d, %v; want 0", got, ok)
	}
}

func TestTimeWeighted(t *testing.T) {
	a, b, c := day(2026, 1, 1), day(2026, 2, 1), day(2026, 3, 1)
	for name, x := range map[string]struct {
		worths []Worth
		flows  []Flow
		want   int64
		ok     bool
	}{
		// 10% up, then $1,000 paid in, then 10% down: 1.1 × 0.9.
		"up and down":        {[]Worth{{a, 1000}, {b, 2100}, {c, 1890}}, []Flow{{b, 1000}}, -10, true},
		"taken out":          {[]Worth{{a, 1000}, {b, 600}, {c, 660}}, []Flow{{b, -500}}, 210, true},
		"started with it":    {[]Worth{{a, 1000}, {c, 1100}}, []Flow{{a, 1000}}, 100, true},
		"empty at first":     {[]Worth{{a, 0}, {b, 1000}, {c, 1050}}, []Flow{{b, 1000}}, 50, true},
		"all lost":           {[]Worth{{a, 1000}, {c, 0}}, nil, -1000, true},
		"never anything":     {[]Worth{{a, 0}, {c, 0}}, nil, 0, false},
		"one day":            {[]Worth{{a, 1000}}, nil, 0, false},
		"owed":               {[]Worth{{a, -1000}, {c, 1000}}, nil, 0, false},
		"less than was paid": {[]Worth{{a, 1000}, {c, 100}}, []Flow{{c, 500}}, 0, false},
	} {
		if got, ok, err := TimeWeighted(x.worths, x.flows); got != x.want || ok != x.ok || err != nil {
			t.Errorf("%s: %d, %v, %v", name, got, ok, err)
		}
	}
	if _, ok, err := TimeWeighted([]Worth{{a, 1000}, {c, 2000}}, []Flow{{b, 1000}}); ok || !errors.Is(err, ErrGap) {
		t.Errorf("a payment without a worth for its day: %v, %v", ok, err)
	}
}

func TestMoneyWeighted(t *testing.T) {
	a, c := day(2025, 1, 1), day(2026, 1, 1)
	half := a.Add(c.Sub(a) / 2)
	for name, x := range map[string]struct {
		start, end int64
		flows      []Flow
		want       int64
		ok         bool
	}{
		"no payments": {1000, 1100, nil, 100, true},
		// x² + x = 2.31 for x = √growth: 1.1² = 1.21.
		"paid in halfway":     {1000000, 2310000, []Flow{{half, 1000000}}, 210, true},
		"unchanged":           {1000, 1000, nil, 0, true},
		"all lost":            {1000, 0, nil, 0, false},
		"only on the day":     {0, 1000, []Flow{{c, 1000}}, 0, false},
		"before and after":    {1000, 1100, []Flow{{a, 500}, {c.AddDate(0, 0, 1), 500}}, 100, true},
		"more taken than was": {0, 0, nil, 0, false},
	} {
		if got, ok := MoneyWeighted(Worth{a, x.start}, Worth{c, x.end}, x.flows); got != x.want || ok != x.ok {
			t.Errorf("%s: %d, %v; want %d, %v", name, got, ok, x.want, x.ok)
		}
	}
	if _, ok := MoneyWeighted(Worth{a, 1}, Worth{a, 2}, nil); ok {
		t.Error("a return within one day")
	}
}

// No yearly rate for less than a year (#627).
func TestYearly(t *testing.T) {
	for _, c := range []struct {
		growth      int64
		from, until time.Time
		want        int64
		ok          bool
	}{
		{60, day(2026, 1, 1), day(2026, 7, 1), 0, false},
		{60, day(2025, 1, 2), day(2026, 1, 1), 0, false},
		{60, day(2025, 1, 1), day(2026, 1, 1), 60, true},
		{60, day(2024, 1, 1), day(2024, 12, 31), 60, true}, // 365 days of a leap year
		{210, day(2024, 1, 1), day(2026, 1, 1), 100, true},
		{100, day(2024, 1, 1), day(2025, 7, 2), 66, true}, // a year and 182 of 365 days
		{-1000, day(2024, 1, 1), day(2026, 1, 1), -1000, true},
	} {
		if got, ok := Yearly(c.growth, c.from, c.until); got != c.want || ok != c.ok {
			t.Errorf("%d from %s to %s: %d, %v", c.growth, c.from, c.until, got, ok)
		}
	}
}

func TestShare(t *testing.T) {
	if got, ok, err := Share(647102, 2166000, 1000); got != 299 || !ok || err != nil {
		t.Errorf("%d, %v, %v; want 29.9%%", got, ok, err)
	}
	if _, ok, _ := Share(5000, 0, 100); ok {
		t.Error("a percentage of nothing")
	}
}

func index(points ...IndexPoint) Index { return Index{Name: "Index", Points: points} }

// The same payments in an index that stood still are worth what was paid in (#627).
func TestSameMoney(t *testing.T) {
	one := quantity.One
	a, b, c := day(2026, 1, 2), day(2026, 2, 2), day(2026, 3, 2)
	flows := []Flow{{b, 500000}}
	still := index(IndexPoint{a, 100 * one}, IndexPoint{c, 100 * one})
	if got, ok, err := still.SameMoney(Worth{a, 1000000}, flows, c); got != 1500000 || !ok || err != nil {
		t.Errorf("%d, %v, %v; want 15,000.00", got, ok, err)
	}
	// $10,000 grows by half, and the $5,000 paid in at 120 by a quarter.
	rising := index(IndexPoint{a, 100 * one}, IndexPoint{b, 120 * one}, IndexPoint{c, 150 * one})
	if got, ok, err := rising.SameMoney(Worth{a, 1000000}, flows, c); got != 2125000 || !ok || err != nil {
		t.Errorf("%d, %v, %v; want 21,250.00", got, ok, err)
	}
	if got, ok, err := rising.SameMoney(Worth{a, 1000000}, flows, b.AddDate(0, 0, -1)); got != 1000000 || !ok || err != nil {
		t.Errorf("before the payment: %d, %v, %v", got, ok, err)
	}
	// It is not carried on for more than a week after its last day, nor back before its first.
	if got, ok, _ := rising.SameMoney(Worth{a, 100}, nil, c.AddDate(0, 0, 7)); !ok || got != 150 {
		t.Errorf("a week later: %d, %v", got, ok)
	}
	if _, ok, _ := rising.SameMoney(Worth{a, 1}, nil, c.AddDate(0, 0, 8)); ok {
		t.Error("compared after the index ends")
	}
	if _, ok, _ := rising.SameMoney(Worth{a.AddDate(0, 0, -1), 1}, nil, c); ok {
		t.Error("compared from before the index begins")
	}
	if _, ok := (Index{}).At(a); ok {
		t.Error("an empty index has a value")
	}
}

// What older versions saved is still read.
func TestSavedIndex(t *testing.T) {
	var x Index
	saved := `{"name":"S&P 500","points":[{"d":"2026-01-02T00:00:00Z","v":4700.5},{"d":"2026-02-02T00:00:00Z","v":4800.123456789}]}`
	if err := json.Unmarshal([]byte(saved), &x); err != nil {
		t.Fatal(err)
	}
	if first, last, ok := x.Span(); !ok || !first.Equal(day(2026, 1, 2)) || !last.Equal(day(2026, 2, 2)) || x.Points[1].Value != number(t, "4800.12345679") {
		t.Errorf("%+v", x)
	}
}

func TestMix(t *testing.T) {
	parts, ok, err := Mix([]int64{1699912, 1113190, 116898}, []int64{6000, 3600, 400})
	if err != nil || !ok {
		t.Fatal(ok, err)
	}
	var percent, move int64
	for _, part := range parts {
		percent, move = percent+part.Percent, move+part.Move
	}
	if percent != 100 || move != 0 || parts[1].Percent != 38 || parts[1].Off != 2 || parts[1].Move != 1113190-1054800 {
		t.Errorf("%+v", parts)
	}
	if parts, ok, err := Mix([]int64{1, 1, 1}, nil); err != nil || !ok || parts[0].Percent != 34 || parts[0].Move != 0 {
		t.Errorf("thirds: %+v, %v, %v", parts, ok, err)
	}
	for name, c := range map[string][2][]int64{
		"nothing":  {{0, 0}, nil},
		"negative": {{5, -1}, nil},
	} {
		if _, ok, err := Mix(c[0], c[1]); ok || err != nil {
			t.Errorf("%s: %v, %v", name, ok, err)
		}
	}
	if _, _, err := Mix([]int64{1, 1}, []int64{0, 0}); err == nil {
		t.Error("targets that add up to nothing were taken")
	}
}

func amounts(t *testing.T, text string) []int64 {
	var out []int64
	for _, part := range strings.Split(text, ",") {
		out = append(out, whole(t, part))
	}
	return out
}

func TestIndexAsProved(t *testing.T) {
	from := day(2020, 1, 1)
	for _, line := range lines(t, "same-money.tsv") {
		paid, values, now := amounts(t, line[0]), amounts(t, line[1]), quantity.Decimal(whole(t, line[2]))
		var x Index
		var flows []Flow
		for i, value := range values {
			x.Points = append(x.Points, IndexPoint{from.AddDate(0, 0, i), quantity.Decimal(value)})
			flows = append(flows, Flow{from.AddDate(0, 0, i), paid[i]})
		}
		last := from.AddDate(0, 0, len(values))
		x.Points = append(x.Points, IndexPoint{last, now})
		if got, ok, err := x.SameMoney(Worth(flows[0]), flows[1:], last); err != nil || !ok || got != whole(t, line[3]) {
			t.Errorf("%v: %d, %v, %v", line, got, ok, err)
		}
	}
}

func TestMixAsProved(t *testing.T) {
	for _, line := range lines(t, "share-mix.tsv") {
		values, targets := amounts(t, line[0]), amounts(t, line[1])
		parts, ok, err := Mix(values, targets)
		if err != nil || !ok {
			t.Fatalf("%v: %v, %v", line, ok, err)
		}
		var percents, moves []int64
		for _, part := range parts {
			percents, moves = append(percents, part.Percent), append(moves, part.Move)
		}
		if !slices.Equal(percents, amounts(t, line[2])) || !slices.Equal(moves, amounts(t, line[3])) {
			t.Errorf("%v: %+v", line, parts)
		}
	}
}
