// SPDX-License-Identifier: MIT

package smoothing

import (
	"bufio"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
)

func parseInt64Field(t *testing.T, lineNo int, name, raw string) int64 {
	t.Helper()
	v, err := strconv.ParseInt(raw, 10, 64)
	if err != nil {
		t.Fatalf("line %d: parse %s %q: %v", lineNo, name, raw, err)
	}
	return v
}

// TestSmoothingMatchesTheProvedModel verifies smoothing.SetAside against every
// row emitted by formal/lean/generate/Smoothing.lean (CashFlux.Smoothing).
func TestSmoothingMatchesTheProvedModel(t *testing.T) {
	file, err := os.Open(filepath.Join("..", "..", "formal", "lean", "vectors", "smoothing.tsv"))
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()

	cadenceByMonths := map[int64]domain.RecurringCadence{
		3:  domain.CadenceQuarterly,
		6:  domain.CadenceTwiceAYear,
		12: domain.CadenceYearly,
	}

	spanRows := 0
	scanner := bufio.NewScanner(file)
	lineNo := 0
	for scanner.Scan() {
		lineNo++
		fields := strings.Split(strings.TrimSuffix(scanner.Text(), "\r"), "\t")
		if len(fields) != 10 || fields[0] != "span" {
			t.Fatalf("line %d: unexpected row %q", lineNo, scanner.Text())
		}
		spanRows++
		amount := parseInt64Field(t, lineNo, "amount", fields[1])
		cadenceMonths := parseInt64Field(t, lineNo, "cadence", fields[2])
		y1 := int(parseInt64Field(t, lineNo, "y1", fields[3]))
		m1 := time.Month(parseInt64Field(t, lineNo, "m1", fields[4]))
		d1 := int(parseInt64Field(t, lineNo, "d1", fields[5]))
		y2 := int(parseInt64Field(t, lineNo, "y2", fields[6]))
		m2 := time.Month(parseInt64Field(t, lineNo, "m2", fields[7]))
		d2 := int(parseInt64Field(t, lineNo, "d2", fields[8]))
		want := parseInt64Field(t, lineNo, "setAside", fields[9])

		cadence, ok := cadenceByMonths[cadenceMonths]
		if !ok {
			t.Fatalf("line %d: unexpected cadence months %d", lineNo, cadenceMonths)
		}
		got, err := SetAside(money.New(amount, "USD"), cadence, date(y1, m1, d1), date(y2, m2, d2))
		if err != nil || got != money.New(want, "USD") {
			t.Fatalf("line %d: SetAside(%d, %s, %04d-%02d-%02d, %04d-%02d-%02d) = %v, %v; want %d USD",
				lineNo, amount, cadence, y1, m1, d1, y2, m2, d2, got, err, want)
		}
	}
	if err := scanner.Err(); err != nil {
		t.Fatal(err)
	}
	if spanRows < 400 {
		t.Fatalf("too few span vectors checked: %d, want >= 400", spanRows)
	}
}

func TestSetAsideCycleBoundaryNoFalseOverflow(t *testing.T) {
	// 14-month span (Nov 2027 -> Jan 2029) crosses two calendar-year cycle boundaries (2027 -> 2029),
	// so to-from == 2 while after < before. The true 14/12 * ((1<<62)+1) fits easily in int64.
	amount := money.New((1<<62)+1, "USD")
	got, err := SetAside(amount, domain.CadenceYearly, date(2027, time.November, 1), date(2029, time.January, 1))
	if err != nil {
		t.Fatalf("SetAside falsely overflowed across cycle boundary: %v", err)
	}
	// Exact: 2*amount - round(10/12 * amount) = 5380300354831952556.
	if want := money.New(5380300354831952556, "USD"); got != want {
		t.Fatalf("SetAside = %v, want %v", got, want)
	}

	// Symmetric negative bill across the same cycle boundary.
	negAmount := money.New(-(1<<62)-2, "USD")
	gotNeg, err := SetAside(negAmount, domain.CadenceYearly, date(2027, time.November, 1), date(2029, time.January, 1))
	if err != nil {
		t.Fatalf("SetAside(negative) falsely overflowed across cycle boundary: %v", err)
	}
	if want := money.New(-5380300354831952557, "USD"); gotNeg != want {
		t.Fatalf("SetAside(negative) = %v, want %v", gotNeg, want)
	}

	// Genuine overflow still reports money.ErrOverflow.
	if _, err := SetAside(money.New(1<<62, "USD"), domain.CadenceYearly, date(2027, time.March, 1), date(2030, time.March, 1)); !errors.Is(err, money.ErrOverflow) {
		t.Fatalf("expected ErrOverflow for 3-year span of 2^62, got %v", err)
	}
}

func TestSetAsideMixedTimezoneAndTwiceAYear(t *testing.T) {
	// Twice-a-year (6-month) cycle sums to the exact bill over 6 months from any day.
	bill := money.New(60001, "USD")
	start := date(2028, time.February, 29)
	got, err := SetAside(bill, domain.CadenceTwiceAYear, start, date(2028, time.August, 29))
	if err != nil || got.Amount <= 0 {
		t.Fatalf("SetAside(twice-a-year, leap day) = %v, %v", got, err)
	}
	full, err := SetAside(bill, domain.CadenceTwiceAYear, date(2027, time.January, 1), date(2027, time.July, 1))
	if err != nil || full != bill {
		t.Fatalf("SetAside(twice-a-year, 6 months) = %v, %v; want %v", full, err, bill)
	}

	// Mixed timezones where end.After(start) is true as an instant, yet end's calendar date
	// precedes start's, must never return a negative set-aside for a positive bill.
	plus14 := time.FixedZone("UTC+14", 14*3600)
	tzStart := time.Date(2027, time.January, 2, 0, 0, 0, 0, plus14) // 2027-01-01 10:00 UTC
	tzEnd := time.Date(2027, time.January, 1, 12, 0, 0, 0, time.UTC)
	if !tzEnd.After(tzStart) {
		t.Fatal("test setup: expected tzEnd.After(tzStart)")
	}
	gotTZ, err := SetAside(money.New(120000, "USD"), domain.CadenceYearly, tzStart, tzEnd)
	if err != nil || gotTZ != money.Zero("USD") {
		t.Fatalf("SetAside(mixed tz) = %v, %v; want 0 USD", gotTZ, err)
	}

	// Negative (BCE) year uses Euclidean cycle division without negative remainder drift.
	bceStart := date(-1, time.January, 1)
	bceEnd := date(0, time.January, 1)
	gotBCE, err := SetAside(money.New(120001, "USD"), domain.CadenceYearly, bceStart, bceEnd)
	if err != nil || gotBCE != money.New(120001, "USD") {
		t.Fatalf("SetAside(BCE full year) = %v, %v; want 120001 USD", gotBCE, err)
	}
}
