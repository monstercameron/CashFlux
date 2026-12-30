// SPDX-License-Identifier: MIT

package esttax

import (
	"errors"
	"math"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/money"
)

func d(y int, m time.Month, day int) time.Time { return time.Date(y, m, day, 0, 0, 0, 0, time.UTC) }

func rate(t *testing.T, num, den int64) money.Rate {
	t.Helper()
	r, err := money.NewRate(num, den)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func estimate(t *testing.T, in Inputs) Estimate {
	t.Helper()
	out, err := For(in)
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// The figures come from the Lean model.
func TestTheEstimateMatchesTheProvedModel(t *testing.T) {
	raw, err := os.ReadFile("../../formal/lean/vectors/tax.tsv")
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(string(raw)), "\n")
	if len(lines) < 1000 {
		t.Fatalf("%d lines", len(lines))
	}
	for _, line := range lines {
		var n []int64
		for _, field := range strings.Split(line, "\t") {
			v, err := strconv.ParseInt(strings.TrimSpace(field), 10, 64)
			if err != nil {
				t.Fatal(err)
			}
			n = append(n, v)
		}
		year := 2025
		if n[1] == 366 {
			year = 2024
		}
		passed, k := d(year, time.January, 1).AddDate(0, 0, int(n[2])-1), n[6]
		tax, err := wholeYear(n[0], rate(t, n[3], 1000), year, passed)
		if err != nil || tax != n[8] {
			t.Fatalf("%s: tax %d, %v", line, tax, err)
		}
		if now, err := due(n[10], int(k), n[7]); err != nil || now != n[11] {
			t.Fatalf("%s: due %d, %v", line, now, err)
		}
		// The rest of the estimate depends on the date and not on the days passed.
		in := Inputs{Year: year, Net: n[0], Rate: rate(t, n[3], 1000), Sent: n[7], Today: DueDates(year)[k-1]}
		if n[4] >= 0 {
			income := int64(HighIncome)
			if n[5] == 110 {
				income++
			}
			in.LastTax, in.LastIncome = &n[4], &income
		}
		got := estimate(t, in)
		if in.LastTax != nil && (*got.Safe != n[9] || got.Target > n[9] || int64(got.SafePercent) != n[5]) {
			t.Fatalf("%s: %+v", line, got)
		}
		if int64(got.Payment) != k || got.Due != in.Today {
			t.Fatalf("%s: payment %d due %v", line, got.Payment, got.Due)
		}
	}
}

// The example of #546: $12,164 since January at 30% on March 15 is $60,000 and $18,000 a year, of which 90% avoid a penalty.
func TestIncomeSinceJanuaryIsScaledToTheYear(t *testing.T) {
	got := estimate(t, Inputs{Year: 2026, Net: 1_216_438, Rate: rate(t, 30, 100), Today: d(2026, time.March, 15)})
	if got.Tax != 1_799_999 || got.Payment != 1 || got.Target != 1_619_999 || got.Now != 405_000 || got.Safe != nil || got.Due != d(2026, time.April, 15) {
		t.Errorf("%+v", got)
	}
}

func TestTheShareOfLastYearsTax(t *testing.T) {
	tax, high, limit, none := int64(4_000_000), int64(HighIncome+1), int64(HighIncome), int64(0)
	in := Inputs{Year: 2026, Net: 50_000_000, Rate: rate(t, 30, 100), Today: d(2026, time.December, 31), LastTax: &tax}
	for _, c := range []struct {
		income *int64
		safe   int64
	}{{nil, 4_000_000}, {&limit, 4_000_000}, {&high, 4_400_000}} {
		in.LastIncome = c.income
		if got := estimate(t, in); *got.Safe != c.safe || got.Target != c.safe {
			t.Errorf("safe %d, target %d, want %d", *got.Safe, got.Target, c.safe)
		}
	}
	half := int64(HighIncomeSeparate)
	in.LastIncome, in.Separate = &half, true
	if got := estimate(t, in); got.SafePercent != SafePercent {
		t.Errorf("a separate return at the limit: %d%%", got.SafePercent)
	}
	half++
	if got := estimate(t, in); got.SafePercent != SafePercentHigh {
		t.Errorf("a separate return above the limit: %d%%", got.SafePercent)
	}
	in.LastTax = &none
	if got := estimate(t, in); got.Target != 0 || got.Now != 0 {
		t.Errorf("without tax last year %+v", got)
	}
}

func TestTheYearOfAReport(t *testing.T) {
	for _, c := range []struct {
		from, to, today time.Time
		year            int
		until           time.Time
	}{
		{d(2025, 4, 1), d(2026, 4, 1), d(2026, 3, 15), 2026, d(2026, 3, 16)},
		{d(2025, 1, 1), d(2026, 1, 1), d(2026, 3, 15), 2025, d(2026, 1, 1)},
		{d(2025, 2, 1), d(2026, 2, 1), d(2026, 1, 10), 2025, d(2026, 1, 1)},
	} {
		got := WindowFor(c.from, c.to, c.today)
		if want := (Window{Year: c.year, From: d(c.year, 1, 1), To: d(c.year+1, 1, 1), Until: c.until}); got != want {
			t.Errorf("%+v, want %+v", got, want)
		}
	}
}

func TestARateAsWritten(t *testing.T) {
	in := Inputs{Year: 2025, Net: 10_000, Today: d(2026, time.January, 1)}
	if got, err := ForPercent(22.5, in); err != nil || got.Tax != 2_250 {
		t.Errorf("%+v, %v", got, err)
	}
	for _, percent := range []float64{math.NaN(), 0, 100} {
		if _, err := ForPercent(percent, in); !errors.Is(err, ErrRate) {
			t.Errorf("%v%%: %v", percent, err)
		}
	}
}

func TestWhichPaymentIsNext(t *testing.T) {
	for _, c := range []struct {
		today         time.Time
		year, payment int
		due           time.Time
	}{
		{d(2026, time.January, 10), 2025, 4, d(2026, time.January, 15)},
		{d(2026, time.January, 15), 2025, 4, d(2026, time.January, 15)},
		{d(2026, time.January, 16), 2026, 1, d(2026, time.April, 15)},
		{d(2026, time.April, 10), 2026, 1, d(2026, time.April, 15)},
		{d(2026, time.April, 16), 2026, 2, d(2026, time.June, 15)},
		{d(2026, time.June, 16), 2026, 3, d(2026, time.September, 15)},
		{d(2026, time.September, 16), 2026, 4, d(2027, time.January, 15)},
		{d(2026, time.December, 31), 2026, 4, d(2027, time.January, 15)},
		{d(2027, time.January, 5), 2026, 4, d(2027, time.January, 15)},
		{d(2027, time.January, 15), 2026, 4, d(2027, time.January, 15)},
	} {
		year := YearOf(c.today)
		got := estimate(t, Inputs{Year: year, Net: 100, Rate: rate(t, 1, 4), Today: c.today})
		if year != c.year || got.Payment != c.payment || got.Due != c.due {
			t.Errorf("%s: %d, payment %d due %s", c.today.Format(time.DateOnly), year, got.Payment, got.Due.Format(time.DateOnly))
		}
	}
	// The day after 2026's final payment moves the default year to 2027, whose rules are not yet published.
	after := d(2027, time.January, 16)
	if year := YearOf(after); year != 2027 {
		t.Errorf("%s: YearOf = %d, want 2027", after.Format(time.DateOnly), year)
	}
	if _, err := For(Inputs{Year: 2027, Net: 100, Rate: rate(t, 1, 4), Today: after}); !errors.Is(err, ErrYear) {
		t.Errorf("2027 on %s: err = %v, want ErrYear", after.Format(time.DateOnly), err)
	}
}

func TestAYearThatIsOverIsNotProjected(t *testing.T) {
	got := estimate(t, Inputs{Year: 2024, Net: 1000, Rate: rate(t, 1, 4), Sent: 300, Today: d(2026, time.May, 1)})
	if got.Tax != 250 || got.Target != 225 || got.Payment != 4 || got.Now != -75 {
		t.Errorf("%+v", got)
	}
	if got := estimate(t, Inputs{Year: 2026, Net: -1000, Rate: rate(t, 1, 4), Today: d(2026, time.May, 1)}); got.Tax != 0 {
		t.Errorf("tax on a loss: %+v", got)
	}
}

func TestWhatCannotBeEstimated(t *testing.T) {
	good := Inputs{Year: 2026, Net: 1000, Rate: rate(t, 1, 4), Today: d(2026, time.May, 1)}
	huge := int64(math.MaxInt64)
	for name, c := range map[string]struct {
		change func(*Inputs)
		want   error
	}{
		"no rate":            {func(in *Inputs) { in.Rate = money.Rate{} }, ErrRate},
		"all of it":          {func(in *Inputs) { in.Rate = rate(t, 1, 1) }, ErrRate},
		"a year not checked": {func(in *Inputs) { in.Year, in.Today = lastYear+1, d(lastYear+1, time.May, 1) }, ErrYear},
		"long ago":           {func(in *Inputs) { in.Year = firstYear - 1 }, ErrYear},
		"not begun":          {func(in *Inputs) { in.Today = d(2025, time.May, 1) }, ErrYear},
		"too much income":    {func(in *Inputs) { in.Net, in.Rate = huge, rate(t, 9, 10) }, nil},
		"too much tax":       {func(in *Inputs) { in.LastTax, in.LastIncome = &huge, &huge }, nil},
		"too much sent":      {func(in *Inputs) { in.Sent = math.MinInt64 }, nil},
	} {
		in := good
		c.change(&in)
		if _, err := For(in); err == nil || (c.want != nil && !errors.Is(err, c.want)) {
			t.Errorf("%s: %v", name, err)
		}
	}
}
