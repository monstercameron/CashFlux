// SPDX-License-Identifier: MIT

package smoothing

import (
	"bufio"
	"errors"
	"math"
	"math/big"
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

// TestSmoothingMatchesTheProvedModel verifies internal/smoothing against every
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

	catchUpRows, aggregateRows, spanRows := 0, 0, 0
	scanner := bufio.NewScanner(file)
	lineNo := 0
	for scanner.Scan() {
		lineNo++
		fields := strings.Split(strings.TrimSuffix(scanner.Text(), "\r"), "\t")
		switch fields[0] {
		case "catchup":
			if len(fields) != 6 {
				t.Fatalf("line %d: catchup row has %d fields, want 6", lineNo, len(fields))
			}
			catchUpRows++
			target := parseInt64Field(t, lineNo, "target", fields[1])
			alreadySaved := parseInt64Field(t, lineNo, "alreadySaved", fields[2])
			months := parseInt64Field(t, lineNo, "months", fields[3])
			wantShortfall := parseInt64Field(t, lineNo, "shortfall", fields[4])
			wantMonthly := parseInt64Field(t, lineNo, "monthly", fields[5])

			gotSF, err := Shortfall(target, alreadySaved)
			if err != nil || gotSF != wantShortfall {
				t.Fatalf("line %d: Shortfall(%d, %d) = %d, %v; want %d", lineNo, target, alreadySaved, gotSF, err, wantShortfall)
			}
			gotMonthly, err := CatchUp(target, alreadySaved, months)
			if err != nil || gotMonthly != wantMonthly {
				t.Fatalf("line %d: CatchUp(%d, %d, %d) = %d, %v; want %d", lineNo, target, alreadySaved, months, gotMonthly, err, wantMonthly)
			}
			gotMoney, err := CatchUpMoney(money.New(target, "USD"), money.New(alreadySaved, "USD"), months)
			if err != nil || gotMoney != money.New(wantMonthly, "USD") {
				t.Fatalf("line %d: CatchUpMoney(%d, %d, %d) = %v, %v; want %d USD", lineNo, target, alreadySaved, months, gotMoney, err, wantMonthly)
			}
			if alreadySaved == 0 {
				gotFresh, err := MonthlyRequired(target, months)
				if err != nil || gotFresh != wantMonthly {
					t.Fatalf("line %d: MonthlyRequired(%d, %d) = %d, %v; want %d", lineNo, target, months, gotFresh, err, wantMonthly)
				}
			}

			// Verify sufficiency, minimality, over-save bound, and catch-up conservation in exact big.Int arithmetic.
			if gotMonthly < 0 {
				t.Fatalf("line %d: negative monthly %d", lineNo, gotMonthly)
			}
			if months > 0 && (target > 0 || alreadySaved >= 0) {
				bt, bs, bm, bq := big.NewInt(target), big.NewInt(alreadySaved), big.NewInt(months), big.NewInt(gotMonthly)
				total := new(big.Int).Add(bs, new(big.Int).Mul(bm, bq))
				if total.Cmp(bt) < 0 {
					t.Fatalf("line %d: sufficiency failed: %d + %d*%d < %d", lineNo, alreadySaved, months, gotMonthly, target)
				}
				if target > 0 && alreadySaved < target {
					if new(big.Int).Add(bs, big.NewInt(gotSF)).Cmp(bt) != 0 {
						t.Fatalf("line %d: conservation failed: %d + %d != %d", lineNo, alreadySaved, gotSF, target)
					}
					less := new(big.Int).Add(bs, new(big.Int).Mul(bm, big.NewInt(gotMonthly-1)))
					if less.Cmp(bt) >= 0 {
						t.Fatalf("line %d: minimality failed: %d + %d*(%d-1) >= %d", lineNo, alreadySaved, months, gotMonthly, target)
					}
					limit := new(big.Int).Add(bt, bm)
					if total.Cmp(limit) >= 0 {
						t.Fatalf("line %d: over-save bound failed: %s >= %s", lineNo, total, limit)
					}
				}
			}

		case "aggregate":
			if len(fields) != 3 {
				t.Fatalf("line %d: aggregate row has %d fields, want 3", lineNo, len(fields))
			}
			aggregateRows++
			wantTotal := parseInt64Field(t, lineNo, "total", fields[2])
			var plans []BillPlan
			if fields[1] != "" {
				for _, entry := range strings.Split(fields[1], ",") {
					parts := strings.Split(entry, ":")
					if len(parts) != 3 {
						t.Fatalf("line %d: malformed bill entry %q", lineNo, entry)
					}
					plans = append(plans, BillPlan{
						Target:       money.New(parseInt64Field(t, lineNo, "target", parts[0]), "USD"),
						AlreadySaved: money.New(parseInt64Field(t, lineNo, "saved", parts[1]), "USD"),
						Months:       parseInt64Field(t, lineNo, "months", parts[2]),
					})
				}
			}
			gotTotal, err := AggregateMonthly(plans, "USD")
			if err != nil || gotTotal != money.New(wantTotal, "USD") {
				t.Fatalf("line %d: AggregateMonthly = %v, %v; want %d USD", lineNo, gotTotal, err, wantTotal)
			}

		case "span":
			if len(fields) != 10 {
				t.Fatalf("line %d: span row has %d fields, want 10", lineNo, len(fields))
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

		default:
			t.Fatalf("line %d: unknown row kind %q", lineNo, fields[0])
		}
	}
	if err := scanner.Err(); err != nil {
		t.Fatal(err)
	}
	if catchUpRows < 400 || aggregateRows < 200 || spanRows < 400 {
		t.Fatalf("too few vectors checked: catchup=%d aggregate=%d span=%d", catchUpRows, aggregateRows, spanRows)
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

func TestCatchUpOverflowAndCurrencyMismatch(t *testing.T) {
	// Target - alreadySaved overflow is surfaced rather than wrapped.
	if _, err := Shortfall(math.MaxInt64, -1); !errors.Is(err, money.ErrOverflow) {
		t.Fatalf("Shortfall(MaxInt64, -1) err = %v, want ErrOverflow", err)
	}
	if _, err := CatchUp(math.MaxInt64, -1, 12); !errors.Is(err, money.ErrOverflow) {
		t.Fatalf("CatchUp(MaxInt64, -1, 12) err = %v, want ErrOverflow", err)
	}

	// MaxInt64 over 2 months must not overflow in ceiling division.
	got, err := CatchUp(math.MaxInt64, 0, 2)
	if err != nil || got != (1<<62) {
		t.Fatalf("CatchUp(MaxInt64, 0, 2) = %d, %v; want %d", got, err, int64(1<<62))
	}

	// Currency mismatch errors.
	if _, err := CatchUpMoney(money.New(10000, "USD"), money.New(2000, "EUR"), 4); !errors.Is(err, money.ErrCurrencyMismatch) {
		t.Fatalf("CatchUpMoney mismatch err = %v, want ErrCurrencyMismatch", err)
	}
	if _, err := AggregateMonthly([]BillPlan{
		{Target: money.New(10000, "EUR"), AlreadySaved: money.New(0, "EUR"), Months: 4},
	}, "USD"); !errors.Is(err, money.ErrCurrencyMismatch) {
		t.Fatalf("AggregateMonthly target mismatch err = %v, want ErrCurrencyMismatch", err)
	}
	if _, err := AggregateMonthly([]BillPlan{
		{Target: money.New(10000, "USD"), AlreadySaved: money.New(0, "EUR"), Months: 4},
	}, "USD"); !errors.Is(err, money.ErrCurrencyMismatch) {
		t.Fatalf("AggregateMonthly saved mismatch err = %v, want ErrCurrencyMismatch", err)
	}

	// Aggregate sum overflow is caught cleanly.
	if _, err := AggregateMonthly([]BillPlan{
		{Target: money.New(math.MaxInt64, "USD"), AlreadySaved: money.Zero("USD"), Months: 1},
		{Target: money.New(1, "USD"), AlreadySaved: money.Zero("USD"), Months: 1},
	}, "USD"); !errors.Is(err, money.ErrOverflow) {
		t.Fatalf("AggregateMonthly overflow err = %v, want ErrOverflow", err)
	}
}

func TestCatchUpReamortizeNeverRatchetsUp(t *testing.T) {
	// Stepping through every month of a $100.01 annual bill while re-amortizing
	// the remaining shortfall never raises the monthly requirement and reaches the exact bill.
	const target int64 = 10001
	var saved int64
	prev := int64(math.MaxInt64)
	for monthsLeft := int64(12); monthsLeft >= 1; monthsLeft-- {
		each, err := CatchUp(target, saved, monthsLeft)
		if err != nil {
			t.Fatalf("month %d: %v", monthsLeft, err)
		}
		if each > prev {
			t.Fatalf("month %d: monthly ratcheted up from %d to %d", monthsLeft, prev, each)
		}
		prev = each
		saved += each
	}
	if saved != target {
		t.Fatalf("re-amortized total = %d, want exact %d", saved, target)
	}
}
