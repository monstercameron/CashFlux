// SPDX-License-Identifier: MIT

package emergencyfund

import (
	"bufio"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/budgeting"
	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
)

// TestEmergencyFundDeriveMatchesTheProvedModel verifies emergencyfund.Derive,
// Basis.EssentialMonthlyMinorChecked, and Size against every kind-4 vector generated from
// formal/lean/CashFlux/Coming.lean, including monotonicity under additional spending and
// 0-decimal JPY / 3-decimal KWD currencies.
func TestEmergencyFundDeriveMatchesTheProvedModel(t *testing.T) {
	file, err := os.Open(filepath.Join("..", "..", "formal", "lean", "vectors", "coming.tsv"))
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()

	checked := 0
	scanner := bufio.NewScanner(file)
	scanner.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	for lineNo := 1; scanner.Scan(); lineNo++ {
		line := strings.TrimRight(scanner.Text(), "\r")
		if line == "" {
			continue
		}
		f := strings.Split(line, "\t")
		if f[0] != "4" {
			continue
		}
		if len(f) != 11 {
			t.Fatalf("line %d: got %d fields, want 11", lineNo, len(f))
		}
		checkDeriveVector(t, lineNo, f)
		checked++
	}
	if err := scanner.Err(); err != nil {
		t.Fatal(err)
	}
	if checked < 120 {
		t.Fatalf("checked only %d emergency-fund vectors, want >= 120", checked)
	}

	// Verify 0-decimal JPY and 3-decimal KWD currencies.
	for _, code := range []string{"JPY", "KWD"} {
		rec := Records{
			Now:   time.Date(2026, time.June, 15, 0, 0, 0, 0, time.UTC),
			Rates: currency.Rates{Base: code},
			Categories: []domain.Category{
				{ID: "rent", CategoryClass: domain.ClassFixed},
				{ID: "car", CategoryClass: domain.ClassNonMonthly},
			},
			Recurring: []domain.Recurring{
				{ID: "r1", CategoryID: "rent", Amount: money.New(-120_000, code), Cadence: domain.CadenceMonthly},
				{ID: "r2", CategoryID: "car", Amount: money.New(-120_000, code), Cadence: domain.CadenceYearly},
			},
			Ledger: budgeting.NettedLedger{
				{ID: "t0", CategoryID: "rent", Amount: money.New(-120_000, code), Date: time.Date(2026, time.March, 5, 0, 0, 0, 0, time.UTC)},
				{ID: "t1", CategoryID: "rent", Amount: money.New(-120_000, code), Date: time.Date(2026, time.April, 5, 0, 0, 0, 0, time.UTC)},
				{ID: "t2", CategoryID: "rent", Amount: money.New(-120_000, code), Date: time.Date(2026, time.May, 5, 0, 0, 0, 0, time.UTC)},
				{ID: "t3", CategoryID: "car", Amount: money.New(-120_000, code), Date: time.Date(2026, time.April, 10, 0, 0, 0, 0, time.UTC)},
			},
		}
		got, err := Derive(rec)
		if err != nil {
			t.Fatalf("%s Derive: %v", code, err)
		}
		sz := Size(got)
		if got.FixedMonthlyMinor != 130_000 || got.EssentialSpendMonthlyMinor != 0 ||
			sz.ThreeMonth != money.New(390_000, code) || sz.SixMonth != money.New(780_000, code) {
			t.Fatalf("%s Derive/Size = (%+v, %+v), want fixed=130000 spend=0 3mo=390000 6mo=780000", code, got, sz)
		}
	}
}

func checkDeriveVector(t *testing.T, lineNo int, f []string) {
	t.Helper()
	parseI := func(s string) int64 {
		v, err := strconv.ParseInt(s, 10, 64)
		if err != nil {
			t.Fatalf("line %d: parse %q: %v", lineNo, s, err)
		}
		return v
	}
	catName := func(n int64) string {
		switch n {
		case 1:
			return "c1"
		case 2:
			return "c2"
		default:
			return ""
		}
	}

	months := int(parseI(f[1]))
	now := time.Date(2026, time.June, 15, 12, 0, 0, 0, time.UTC)
	rec := Records{
		Now:   now,
		Rates: currency.Rates{Base: "USD"},
		Categories: []domain.Category{
			{ID: "c1", CategoryClass: domain.ClassFixed},
			{ID: "c2", CategoryClass: domain.ClassNonMonthly},
		},
	}
	if f[2] != "" {
		for i, entry := range strings.Split(f[2], ";") {
			p := strings.Split(entry, ":")
			rec.Recurring = append(rec.Recurring, domain.Recurring{
				ID: fmt.Sprintf("b%d", i), CategoryID: catName(parseI(p[0])),
				Cadence: domain.RecurringCadence(p[1]), Amount: usd(-parseI(p[2])),
			})
		}
	}
	// Anchor the window to exactly `months` whole months before June 2026 using a zero-amount
	// transaction on the first day of that earliest month (never counted as spending).
	if months > 0 {
		first := time.Date(2026, time.Month(6-months), 1, 0, 0, 0, 0, time.UTC)
		rec.Ledger = append(rec.Ledger, domain.Transaction{
			ID: "anchor", CategoryID: "c1", Amount: usd(0), Date: first,
		})
	}
	if f[3] != "" && months > 0 {
		inWin := time.Date(2026, time.May, 10, 0, 0, 0, 0, time.UTC)
		for i, entry := range strings.Split(f[3], ";") {
			p := strings.Split(entry, ":")
			rec.Ledger = append(rec.Ledger, domain.Transaction{
				ID: fmt.Sprintf("t%d", i), CategoryID: catName(parseI(p[0])),
				Amount: usd(-parseI(p[1])), Date: inWin,
			})
		}
	}

	wantFixed, wantSpend, wantEm := parseI(f[5]), parseI(f[6]), parseI(f[7])
	wantThree, wantSix, wantAfter := parseI(f[8]), parseI(f[9]), parseI(f[10])

	got, err := Derive(rec)
	if err != nil {
		t.Fatalf("line %d: Derive: %v", lineNo, err)
	}
	em, err := got.EssentialMonthlyMinorChecked()
	if err != nil {
		t.Fatalf("line %d: EssentialMonthlyMinorChecked: %v", lineNo, err)
	}
	sz := Size(got)
	if got.FixedMonthlyMinor != wantFixed || got.EssentialSpendMonthlyMinor != wantSpend ||
		em != wantEm || sz.ThreeMonth.Amount != wantThree || sz.SixMonth.Amount != wantSix {
		t.Fatalf("line %d: Derive/Size = (fixed=%d spend=%d em=%d 3mo=%d 6mo=%d), want (%d %d %d %d %d)",
			lineNo, got.FixedMonthlyMinor, got.EssentialSpendMonthlyMinor, em,
			sz.ThreeMonth.Amount, sz.SixMonth.Amount,
			wantFixed, wantSpend, wantEm, wantThree, wantSix)
	}

	// Adding an extra essential spending transaction within the same window never lowers the target.
	if months > 0 {
		ep := strings.Split(f[4], ":")
		more := rec
		more.Ledger = append(append(budgeting.NettedLedger{}, rec.Ledger...), domain.Transaction{
			ID: "extra", CategoryID: catName(parseI(ep[0])), Amount: usd(-parseI(ep[1])),
			Date: time.Date(2026, time.May, 15, 0, 0, 0, 0, time.UTC),
		})
		gotMore, err := Derive(more)
		if err != nil {
			t.Fatalf("line %d: Derive(more): %v", lineNo, err)
		}
		emMore := gotMore.EssentialMonthlyMinor()
		if emMore != wantAfter || emMore < em {
			t.Fatalf("line %d: after extra spend em=%d (want %d, before %d)", lineNo, emMore, wantAfter, em)
		}
	}
}
