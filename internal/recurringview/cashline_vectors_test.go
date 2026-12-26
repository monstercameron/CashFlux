// SPDX-License-Identifier: MIT

package recurringview

import (
	"os"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/monstercameron/CashFlux/internal/money"
)

// TestCashLineVectorsMatchTheProvedModel verifies recurringview.Balances and the exact
// overdrawn-account cash-line invariants against every vector written by
// formal/lean/generate/Recurring.lean (cashline.tsv).
func TestCashLineVectorsMatchTheProvedModel(t *testing.T) {
	raw, err := os.ReadFile("../../formal/lean/vectors/cashline.tsv")
	if err != nil {
		t.Fatal(err)
	}
	parseInt := func(s string) int64 {
		n, err := strconv.ParseInt(s, 10, 64)
		if err != nil {
			t.Fatalf("parse %q: %v", s, err)
		}
		return n
	}
	parseList := func(s string) []int64 {
		if s == "" {
			return nil
		}
		parts := strings.Split(s, ",")
		out := make([]int64, len(parts))
		for i, p := range parts {
			out[i] = parseInt(p)
		}
		return out
	}

	count := 0
	overdrawnCount := 0
	billsOnlyCount := 0
	for line := range strings.Lines(string(raw)) {
		line = strings.TrimRight(line, "\r\n")
		if line == "" {
			continue
		}
		cols := strings.Split(line, "\t")
		if len(cols) != 8 {
			t.Fatalf("line %d: got %d columns, want 8: %q", count+1, len(cols), line)
		}

		accounts := parseList(cols[0])
		wantPos := parseInt(cols[2])
		wantOver := parseInt(cols[3])
		wantStart := parseInt(cols[4])
		wantBals := parseList(cols[5])
		wantLow := parseInt(cols[6])
		wantDepth := parseInt(cols[7])

		// Overdrawn accounts are never dropped or floored to 0 before summing.
		var pos, over, exactSum int64
		hasOverdrawn := false
		for _, bal := range accounts {
			exactSum += bal
			if bal >= 0 {
				pos += bal
			} else {
				over += -bal
				hasOverdrawn = true
			}
		}
		if pos != wantPos || over != wantOver || pos-over != wantStart || exactSum != wantStart {
			t.Fatalf("line %d: accounts=%v pos=%d over=%d start=%d sum=%d, want pos=%d over=%d start=%d",
				count+1, accounts, pos, over, pos-over, exactSum, wantPos, wantOver, wantStart)
		}
		if hasOverdrawn {
			overdrawnCount++
			if wantStart >= wantPos {
				t.Fatalf("line %d: overdrawn accounts must reduce start (%d) strictly below positive-only sum (%d)",
					count+1, wantStart, wantPos)
			}
		}

		var days [][]money.Money
		var incomes, bills []int64
		billsOnly := true
		for _, pair := range strings.Split(strings.TrimSuffix(cols[1], ";"), ";") {
			parts := strings.Split(pair, ",")
			if len(parts) != 2 {
				t.Fatalf("line %d: bad day flow %q", count+1, pair)
			}
			inc, bill := parseInt(parts[0]), parseInt(parts[1])
			incomes = append(incomes, inc)
			bills = append(bills, bill)
			if inc > bill {
				billsOnly = false
			}
			days = append(days, []money.Money{money.New(inc, "USD"), money.New(-bill, "USD")})
		}

		gotBals, lowIdx, err := Balances(money.New(wantStart, "USD"), days)
		if err != nil {
			t.Fatalf("line %d: Balances: %v", count+1, err)
		}
		wantMoney := make([]money.Money, len(wantBals))
		for i, b := range wantBals {
			wantMoney[i] = money.New(b, "USD")
		}
		if !slices.Equal(gotBals, wantMoney) {
			t.Fatalf("line %d: balances=%v, want %v", count+1, gotBals, wantMoney)
		}
		if gotBals[lowIdx].Amount != wantLow || slices.Index(gotBals, money.New(wantLow, "USD")) != lowIdx {
			t.Fatalf("line %d: lowIdx=%d (%v), want %d", count+1, lowIdx, gotBals[lowIdx], wantLow)
		}

		// Daily step conservation: bal[d] = bal[d-1] + income[d] - bills[d].
		prev := wantStart
		for i := range gotBals {
			wantStep := prev + incomes[i] - bills[i]
			if gotBals[i].Amount != wantStep {
				t.Fatalf("line %d day %d: bal=%d, want %d+%d-%d=%d", count+1, i, gotBals[i].Amount, prev, incomes[i], bills[i], wantStep)
			}
			if gotBals[i].Amount < wantLow {
				t.Fatalf("line %d day %d: bal=%d below low=%d", count+1, i, gotBals[i].Amount, wantLow)
			}
			dayDepth := max(-gotBals[i].Amount, 0)
			if dayDepth > wantDepth {
				t.Fatalf("line %d day %d: depth=%d > wantDepth=%d", count+1, i, dayDepth, wantDepth)
			}
			prev = gotBals[i].Amount
		}

		// Minimum point <= starting balance on non-increasing (bills-only) lines.
		if billsOnly {
			billsOnlyCount++
			if wantLow > wantStart {
				t.Fatalf("line %d: bills-only low=%d > start=%d", count+1, wantLow, wantStart)
			}
			if wantLow != gotBals[len(gotBals)-1].Amount {
				t.Fatalf("line %d: bills-only low=%d != end=%d", count+1, wantLow, gotBals[len(gotBals)-1].Amount)
			}
		}

		// Exact overdraft depth.
		gotDepth := max(-gotBals[lowIdx].Amount, 0)
		if gotDepth != wantDepth {
			t.Fatalf("line %d: overdraftDepth=%d, want %d", count+1, gotDepth, wantDepth)
		}
		count++
	}
	if count < 1000 {
		t.Fatalf("only %d cashline vectors", count)
	}
	if overdrawnCount == 0 || billsOnlyCount == 0 {
		t.Fatalf("expected both overdrawn (%d) and bills-only (%d) vectors", overdrawnCount, billsOnlyCount)
	}
}
