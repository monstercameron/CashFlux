// SPDX-License-Identifier: MIT

package esttax

import (
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/leanvectors"
	"github.com/monstercameron/CashFlux/internal/money"
)

func parseOptI64(t *testing.T, s string) *int64 {
	t.Helper()
	if s == "N" {
		return nil
	}
	v, err := strconv.ParseInt(s, 10, 64)
	if err != nil {
		t.Fatalf("parseInt64(%q): %v", s, err)
	}
	return &v
}

// TestEstTaxPropertiesMatchTheProvedModel verifies esttax.For against
// formal/lean/vectors/shared-costs-tax.tsv (CashFlux.SharedCosts), exercising
// row-15 edge cases: safe-harbor threshold edges ($150k/$75k), refunds/losses,
// nothing earned, withholding/sent above the tax, leap year, day 31, and
// monotonicity as income or prior-year income rises.
func TestEstTaxPropertiesMatchTheProvedModel(t *testing.T) {
	checked := 0
	for idx, line := range leanvectors.Lines(t, "shared-costs-tax.tsv") {
		f := strings.Split(line, "\t")
		if f[0] != "tax" {
			continue
		}
		lineNo := idx + 1
		if len(f) != 20 {
			t.Fatalf("line %d: tax row has %d fields, want 20", lineNo, len(f))
		}
		checked++
		year, _ := strconv.Atoi(f[1])
		month, _ := strconv.Atoi(f[2])
		day, _ := strconv.Atoi(f[3])
		inc, _ := strconv.ParseInt(f[4], 10, 64)
		ded, _ := strconv.ParseInt(f[5], 10, 64)
		rateBps, _ := strconv.ParseInt(f[6], 10, 64)
		lastTax := parseOptI64(t, f[7])
		lastInc := parseOptI64(t, f[8])
		sep := f[9] == "1"
		sent, _ := strconv.ParseInt(f[10], 10, 64)

		wantYearTax, _ := strconv.ParseInt(f[11], 10, 64)
		wantSafePct, _ := strconv.Atoi(f[13])
		wantSafe := parseOptI64(t, f[14])
		wantTarget, _ := strconv.ParseInt(f[15], 10, 64)
		wantPay, _ := strconv.Atoi(f[16])
		wantDueShare, _ := strconv.ParseInt(f[17], 10, 64)
		wantNow, _ := strconv.ParseInt(f[18], 10, 64)

		r, err := money.NewRate(rateBps, 10000)
		if err != nil {
			t.Fatalf("line %d: rate: %v", lineNo, err)
		}
		in := Inputs{
			Year: year, Net: inc - ded, Rate: r,
			LastTax: lastTax, LastIncome: lastInc, Separate: sep,
			Sent: sent, Today: time.Date(year, time.Month(month), day, 0, 0, 0, 0, time.UTC),
		}
		got, err := For(in)
		if err != nil {
			t.Fatalf("line %d: For err = %v", lineNo, err)
		}
		if got.Tax != wantYearTax || got.Target != wantTarget || got.Payment != wantPay || got.Now != wantNow {
			t.Fatalf("line %d: For = (Tax=%d Target=%d Pay=%d Now=%d), want (%d %d %d %d)",
				lineNo, got.Tax, got.Target, got.Payment, got.Now, wantYearTax, wantTarget, wantPay, wantNow)
		}
		if (got.Safe == nil) != (wantSafe == nil) || (got.Safe != nil && (*got.Safe != *wantSafe || got.SafePercent != wantSafePct)) {
			t.Fatalf("line %d: Safe = (%v, %d%%), want (%v, %d%%)", lineNo, got.Safe, got.SafePercent, wantSafe, wantSafePct)
		}
		if sent+got.Now != wantDueShare {
			t.Fatalf("line %d: sent(%d) + now(%d) != dueShare(%d)", lineNo, sent, got.Now, wantDueShare)
		}
		// Monotonicity check: +1 cent of income never lowers Tax, Target, or Now.
		inPlus := in
		inPlus.Net = inc + 1 - ded
		gotPlus, err := For(inPlus)
		if err != nil {
			t.Fatalf("line %d: For(+1) err = %v", lineNo, err)
		}
		if gotPlus.Tax < got.Tax || gotPlus.Target < got.Target || gotPlus.Now < got.Now {
			t.Fatalf("line %d: tax fell when income rose by 1 cent: %+v -> %+v", lineNo, got, gotPlus)
		}
	}
	if checked < 60 {
		t.Fatalf("too few tax vectors checked: %d", checked)
	}
}
