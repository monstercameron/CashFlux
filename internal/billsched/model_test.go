// SPDX-License-Identifier: MIT

package billsched

import (
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
)

func parseYMD(t *testing.T, raw string) time.Time {
	t.Helper()
	parts := strings.Split(raw, "-")
	if len(parts) != 3 {
		t.Fatalf("bad date %q", raw)
	}
	y, errY := strconv.Atoi(parts[0])
	m, errM := strconv.Atoi(parts[1])
	d, errD := strconv.Atoi(parts[2])
	if errY != nil || errM != nil || errD != nil {
		t.Fatalf("bad date %q: %v %v %v", raw, errY, errM, errD)
	}
	return time.Date(y, time.Month(m), d, 0, 0, 0, 0, time.UTC)
}

func formatYMD(d time.Time) string {
	return strconv.Itoa(d.Year()) + "-" + strconv.Itoa(int(d.Month())) + "-" + strconv.Itoa(d.Day())
}

// TestBillSchedMatchesProvedModel checks Go parity against every vector produced by
// formal/lean/CashFlux/BillSched.lean and formal/lean/generate/BillSched.lean.
func TestBillSchedMatchesProvedModel(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("..", "..", "formal", "lean", "vectors", "bill-sched.tsv"))
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(strings.ReplaceAll(string(raw), "\r\n", "\n")), "\n")
	if len(lines) < 500 {
		t.Fatalf("only %d vector rows, want at least 500", len(lines))
	}

	rates := currency.Rates{Base: "USD"}
	for idx, line := range lines {
		f := strings.Split(line, "\t")
		if len(f) != 14 {
			t.Fatalf("row %d: got %d fields, want 14 (%q)", idx, len(f), line)
		}
		anchor := parseYMD(t, f[0])
		freq := f[1]
		from := parseYMD(t, f[2])
		horizonDays, err := strconv.Atoi(f[3])
		if err != nil {
			t.Fatalf("row %d horizon: %v", idx, err)
		}
		yearlyIncome, err := strconv.ParseInt(f[4], 10, 64)
		if err != nil {
			t.Fatalf("row %d yearlyIncome: %v", idx, err)
		}
		startMinor, err := strconv.ParseInt(f[5], 10, 64)
		if err != nil {
			t.Fatalf("row %d startMinor: %v", idx, err)
		}
		billOffset, err := strconv.Atoi(f[6])
		if err != nil {
			t.Fatalf("row %d billOffset: %v", idx, err)
		}
		billAmount, err := strconv.ParseInt(f[7], 10, 64)
		if err != nil {
			t.Fatalf("row %d billAmount: %v", idx, err)
		}
		wantPerPay, err := strconv.ParseInt(f[8], 10, 64)
		if err != nil {
			t.Fatalf("row %d wantPerPay: %v", idx, err)
		}
		wantDates := f[9]
		wantWindowInc, err := strconv.ParseInt(f[10], 10, 64)
		if err != nil {
			t.Fatalf("row %d wantWindowInc: %v", idx, err)
		}
		wantEndBal, err := strconv.ParseInt(f[11], 10, 64)
		if err != nil {
			t.Fatalf("row %d wantEndBal: %v", idx, err)
		}
		wantLowBal, err := strconv.ParseInt(f[12], 10, 64)
		if err != nil {
			t.Fatalf("row %d wantLowBal: %v", idx, err)
		}
		wantShorts, err := strconv.Atoi(f[13])
		if err != nil {
			t.Fatalf("row %d wantShorts: %v", idx, err)
		}

		// 1. IncomePerPayday parity.
		flows := []domain.Recurring{
			{Amount: money.New(yearlyIncome, "USD"), Cadence: domain.CadenceYearly},
		}
		gotPerPay, err := IncomePerPayday(flows, rates, freq)
		if err != nil {
			t.Fatalf("row %d: IncomePerPayday error: %v", idx, err)
		}
		if gotPerPay != wantPerPay {
			t.Fatalf("row %d: IncomePerPayday(%d, %s) = %d, want %d", idx, yearlyIncome, freq, gotPerPay, wantPerPay)
		}

		// 2. Paydays parity, strict ordering, and valid calendar bounds.
		gotPaydays := Paydays(anchor, freq, from, horizonDays)
		end := from.AddDate(0, 0, horizonDays)
		gotFormatted := make([]string, len(gotPaydays))
		for i, d := range gotPaydays {
			if d.Before(from) || d.After(end) {
				t.Fatalf("row %d: payday %s outside [%s, %s]", idx, d, from, end)
			}
			if i > 0 && !gotPaydays[i-1].Before(d) {
				t.Fatalf("row %d: paydays not strictly increasing at %d: %s then %s", idx, i, gotPaydays[i-1], d)
			}
			lastDay := time.Date(d.Year(), d.Month()+1, 0, 0, 0, 0, 0, time.UTC).Day()
			if d.Day() < 1 || d.Day() > lastDay {
				t.Fatalf("row %d: invalid calendar day %s (month length %d)", idx, d, lastDay)
			}
			gotFormatted[i] = formatYMD(d)
		}
		if gotDates := strings.Join(gotFormatted, ","); gotDates != wantDates {
			t.Fatalf("row %d: Paydays(%s, %s, %s, %d) = %q, want %q",
				idx, f[0], freq, f[2], horizonDays, gotDates, wantDates)
		}

		// 3. Exact window income sum conservation.
		if gotWindowInc := int64(len(gotPaydays)) * gotPerPay; gotWindowInc != wantWindowInc {
			t.Fatalf("row %d: window income %d != %d", idx, gotWindowInc, wantWindowInc)
		}

		// 4. Daily projection parity and balance conservation.
		billDate := from.AddDate(0, 0, billOffset)
		items := []Item{{ID: "bill", Name: "Bill", Amount: billAmount, Due: billDate, Movable: true}}
		assign := map[string]time.Time{"bill": billDate}
		pr, ok := Project(startMinor, items, assign, gotPaydays, gotPerPay, from, horizonDays)
		if !ok {
			t.Fatalf("row %d: Project returned ok=false", idx)
		}
		if len(pr.Days) != horizonDays+1 {
			t.Fatalf("row %d: len(Days) = %d, want %d", idx, len(pr.Days), horizonDays+1)
		}
		var sumIn, sumOut int64
		for i, day := range pr.Days {
			if i > 0 && !pr.Days[i-1].Date.Before(day.Date) {
				t.Fatalf("row %d: projection dates not strictly increasing at %d", idx, i)
			}
			sumIn += day.InMinor
			sumOut += day.OutMinor
		}
		if sumIn != wantWindowInc || sumOut != billAmount {
			t.Fatalf("row %d: sums (in=%d, out=%d), want (in=%d, out=%d)", idx, sumIn, sumOut, wantWindowInc, billAmount)
		}
		gotEndBal := pr.Days[len(pr.Days)-1].ClosingMinor
		if gotEndBal != wantEndBal || gotEndBal != startMinor+wantWindowInc-billAmount {
			t.Fatalf("row %d: endBal = %d, want %d", idx, gotEndBal, wantEndBal)
		}
		if pr.LowMinor != wantLowBal {
			t.Fatalf("row %d: lowBal = %d, want %d", idx, pr.LowMinor, wantLowBal)
		}
		if pr.DaysShort != wantShorts {
			t.Fatalf("row %d: daysShort = %d, want %d", idx, pr.DaysShort, wantShorts)
		}
	}
}

// TestProjectCanonicalizesTimeOfDayAndTimezone verifies the fix where Project previously
// dropped same-day UTC-midnight paydays when `from` carried a time-of-day or non-UTC zone.
func TestProjectCanonicalizesTimeOfDayAndTimezone(t *testing.T) {
	// `from` at 14:30 UTC; payday on same day at 00:00 UTC must still be credited.
	fromAfternoon := time.Date(2026, time.August, 1, 14, 30, 0, 0, time.UTC)
	paydayUTC := time.Date(2026, time.August, 1, 0, 0, 0, 0, time.UTC)
	pr, ok := Project(10_000, nil, nil, []time.Time{paydayUTC}, 50_000, fromAfternoon, 10)
	if !ok {
		t.Fatal("expected projection")
	}
	if pr.Days[0].InMinor != 50_000 || pr.Days[0].ClosingMinor != 60_000 {
		t.Fatalf("day 0 = %+v, want InMinor=50000 ClosingMinor=60000", pr.Days[0])
	}

	// Non-UTC timezone (+09:00): payday on the last day of the horizon must not be dropped.
	tokyo := time.FixedZone("JST", 9*60*60)
	fromTokyo := time.Date(2026, time.August, 1, 0, 0, 0, 0, tokyo)
	paydayEnd := time.Date(2026, time.August, 11, 0, 0, 0, 0, time.UTC)
	prTokyo, ok := Project(10_000, nil, nil, []time.Time{paydayEnd}, 40_000, fromTokyo, 10)
	if !ok {
		t.Fatal("expected projection")
	}
	last := prTokyo.Days[len(prTokyo.Days)-1]
	if last.InMinor != 40_000 || last.ClosingMinor != 50_000 {
		t.Fatalf("last day = %+v, want InMinor=40000 ClosingMinor=50000", last)
	}
	// Must agree identically with simulate on canonicalized inputs.
	m := simulate(10_000, nil, nil, canonDays([]time.Time{paydayEnd}), 40_000, midnight(fromTokyo), 10)
	if m.Low != prTokyo.LowMinor || !m.LowDate.Equal(prTokyo.LowDate) {
		t.Fatalf("simulate low (%d, %v) != Project low (%d, %v)", m.Low, m.LowDate, prTokyo.LowMinor, prTokyo.LowDate)
	}
}

// TestOptimizeCheckedCanonicalizesPaydaysAndDayZero verifies OptimizeChecked counts
// non-UTC paydays and day-0 paydays identically to Optimize/simulate.
func TestOptimizeCheckedCanonicalizesPaydaysAndDayZero(t *testing.T) {
	tokyo := time.FixedZone("JST", 9*60*60)
	from := date(2026, time.July, 1)
	// Same calendar day as `from` in +09:00 is 2026-06-30 15:00 UTC (before UTC midnight).
	payOnFrom := time.Date(2026, time.July, 1, 0, 0, 0, 0, tokyo)
	if _, err := OptimizeChecked(0, nil, []time.Time{payOnFrom}, math.MaxInt64/2+1, from, 5, 0); err == nil {
		t.Fatal("OptimizeChecked failed to detect overflow on non-UTC payday on from")
	}
	// horizonDays == 0 still evaluates day 0 in simulate.
	if _, err := OptimizeChecked(0, nil, []time.Time{from}, math.MaxInt64/2+1, from, 0, 0); err == nil {
		t.Fatal("OptimizeChecked failed to detect overflow on day-0 payday when horizonDays=0")
	}
}

// TestSimulateIgnoresPreWindowPaydaysForPeriodLoad verifies bills before the first
// in-window payday anchor at `from`, matching Optimize's periodOf.
func TestSimulateIgnoresPreWindowPaydaysForPeriodLoad(t *testing.T) {
	from := date(2026, time.July, 10)
	preWindowPayday := date(2026, time.July, 1)
	inWindowPayday := date(2026, time.July, 15)
	items := []Item{{ID: "early", Name: "Early", Amount: 5000, Due: date(2026, time.July, 12)}}
	assign := map[string]time.Time{"early": date(2026, time.July, 12)}
	m := simulate(10_000, items, assign, []time.Time{preWindowPayday, inWindowPayday}, 50_000, from, 20)
	if len(m.Loads) != 1 || !m.Loads[0].Payday.Equal(from) {
		t.Fatalf("loads = %+v, want single pseudo-period anchored at %s", m.Loads, from)
	}
}

// TestClampDayAndPaydaysEdgeCases verifies clampDay lower/upper clamping and zero-from guard.
func TestClampDayAndPaydaysEdgeCases(t *testing.T) {
	if got := clampDay(2026, time.March, 0, time.UTC); got.Format("2006-01-02") != "2026-03-01" {
		t.Fatalf("clampDay(0) = %s, want 2026-03-01", got.Format("2006-01-02"))
	}
	if got := clampDay(2026, time.March, -5, time.UTC); got.Format("2006-01-02") != "2026-03-01" {
		t.Fatalf("clampDay(-5) = %s, want 2026-03-01", got.Format("2006-01-02"))
	}
	if got := clampDay(2024, time.February, 31, time.UTC); got.Format("2006-01-02") != "2024-02-29" {
		t.Fatalf("leap Feb clamp = %s, want 2024-02-29", got.Format("2006-01-02"))
	}
	if got := clampDay(2100, time.February, 31, time.UTC); got.Format("2006-01-02") != "2100-02-28" {
		t.Fatalf("century non-leap Feb clamp = %s, want 2100-02-28", got.Format("2006-01-02"))
	}
	if got := Paydays(date(2026, 7, 1), "weekly", time.Time{}, 30); got != nil {
		t.Fatalf("zero from should yield nil paydays, got %v", got)
	}
	// IncomePerPayday with empty rates.Base defaults consistently to USD.
	ratesNoBase := currency.Rates{Rates: currency.Quotes(map[string]float64{"EUR": 2})}
	got, err := IncomePerPayday([]domain.Recurring{
		{Amount: money.New(12000, "EUR"), Cadence: domain.CadenceMonthly},
	}, ratesNoBase, "monthly")
	if err != nil || got != 24000 {
		t.Fatalf("IncomePerPayday with empty Base = %d, %v; want 24000, nil", got, err)
	}
}

// TestSemimonthlyFirstAndFifteenthAlternation verifies exact parity with CashFlux.BillSched.nextSemi15.
func TestSemimonthlyFirstAndFifteenthAlternation(t *testing.T) {
	cur := date(2024, time.January, 1)
	const months = 24
	const amount int64 = 125_00
	var total int64
	for i := 0; i < 2*months; i++ {
		wantDay := 1
		if i%2 == 1 {
			wantDay = 15
		}
		if cur.Day() != wantDay {
			t.Fatalf("step %d: got day %d on %s, want %d", i, cur.Day(), cur.Format("2006-01-02"), wantDay)
		}
		total += amount
		next := domain.CadenceSemimonthly.Next(cur)
		if !cur.Before(next) {
			t.Fatalf("step %d: not strictly increasing: %s -> %s", i, cur, next)
		}
		cur = next
	}
	if total != 2*months*amount {
		t.Fatalf("total = %d, want %d", total, 2*months*amount)
	}
	if cur.Format("2006-01-02") != "2026-01-01" {
		t.Fatalf("after 24 months ended at %s, want 2026-01-01", cur.Format("2006-01-02"))
	}
}
