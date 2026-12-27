// SPDX-License-Identifier: MIT

package goals

import (
	"strconv"
	"strings"
	"testing"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/goalplan"
	"github.com/monstercameron/CashFlux/internal/kernelread/saving"
	"github.com/monstercameron/CashFlux/internal/leanvectors"
	"github.com/monstercameron/CashFlux/internal/money"
)

var goalSharingCodes = []string{"USD", "EUR", "JPY", "KWD", "VND", "KRW", "COP"}

func goalSharingRates(t *testing.T) currency.Rates {
	t.Helper()
	mustRate := func(num, den int64) money.Rate {
		r, err := money.NewRate(num, den)
		if err != nil {
			t.Fatal(err)
		}
		return r
	}
	return currency.Rates{
		Base: "USD",
		Rates: map[string]money.Rate{
			"EUR": mustRate(113, 100),
			"JPY": mustRate(67, 10000),
			"KWD": mustRate(325, 100),
			"VND": mustRate(4, 100000),
			"KRW": mustRate(7, 10000),
			"COP": mustRate(25, 100000),
		},
	}
}

func parseVectorInts(t *testing.T, line string) []int64 {
	t.Helper()
	parts := strings.Split(line, "\t")
	out := make([]int64, len(parts))
	for i, p := range parts {
		v, err := strconv.ParseInt(p, 10, 64)
		if err != nil {
			t.Fatalf("parse %q in %q: %v", p, line, err)
		}
		out[i] = v
	}
	return out
}

func TestConvertDownMatchesTheProvedModel(t *testing.T) {
	rates := goalSharingRates(t)
	checked := 0
	for i, line := range leanvectors.Lines(t, "goal-sharing-convert.tsv") {
		v := parseVectorInts(t, line)
		if v[0] != 0 {
			continue
		}
		if len(v) != 10 {
			t.Fatalf("line %d: got %d fields, want 10", i+1, len(v))
		}
		fromCode, toCode := goalSharingCodes[v[1]], goalSharingCodes[v[2]]
		amount, wantDown, wantBack := v[3], v[5], v[6]
		got, err := convertDown(money.New(amount, fromCode), toCode, rates)
		if err != nil {
			t.Fatalf("line %d (%d %s -> %s): %v", i+1, amount, fromCode, toCode, err)
		}
		if got.Amount != wantDown || got.Currency != toCode {
			t.Fatalf("line %d (%d %s -> %s): convertDown = %v, want %d %s", i+1, amount, fromCode, toCode, got, wantDown, toCode)
		}
		back, err := rates.Convert(got, fromCode)
		if err != nil {
			t.Fatalf("line %d round-trip: %v", i+1, err)
		}
		if back.Amount != wantBack || back.Amount > amount {
			t.Fatalf("line %d (%d %s -> %s): round-trip = %d, want %d (<= %d)", i+1, amount, fromCode, toCode, back.Amount, wantBack, amount)
		}
		checked++
	}
	if checked < 180 {
		t.Fatalf("only checked %d convertDown rows", checked)
	}
	if _, err := convertDown(money.New(100, "USD"), "BHD", rates); err == nil {
		t.Error("expected missing-rate error for BHD")
	}
}

func TestProposalWithinMatchesTheProvedModel(t *testing.T) {
	rates := goalSharingRates(t)
	checked := 0
	for i, line := range leanvectors.Lines(t, "goal-sharing-convert.tsv") {
		v := parseVectorInts(t, line)
		if v[0] != 1 {
			continue
		}
		if len(v) != 16 {
			t.Fatalf("line %d: got %d fields, want 16", i+1, len(v))
		}
		freeUSD, c0, left0, c1, left1 := v[1], goalSharingCodes[v[2]], v[3], goalSharingCodes[v[4]], v[5]
		acctCode := [2]string{c0, c1}
		acctID := [2]string{"a0", "a1"}
		p := &sharing{
			in:   look{Book: saving.Book{Rates: rates}},
			left: map[string]int64{"a0": left0, "a1": left1},
			free: freeUSD,
		}
		needs := [3]struct {
			acct int64
			need int64
			want int64
		}{
			{v[6], v[7], v[12]},
			{v[8], v[9], v[13]},
			{v[10], v[11], v[14]},
		}
		var baseSum int64
		acctUsed := map[string]int64{}
		for idx, g := range needs {
			code := acctCode[g.acct]
			aid := acctID[g.acct]
			capAmt := min(g.need, max(p.left[aid], 0))
			got, err := p.within(money.New(capAmt, code))
			if err != nil {
				t.Fatalf("line %d goal %d: %v", i+1, idx, err)
			}
			if got.Amount != g.want {
				t.Fatalf("line %d goal %d (%s, free=%d, cap=%d): within = %d, want %d", i+1, idx, code, freeUSD, capAmt, got.Amount, g.want)
			}
			p.left[aid] -= got.Amount
			acctUsed[aid] += got.Amount
			val, err := rates.ToBase(got)
			if err != nil {
				t.Fatalf("line %d base: %v", i+1, err)
			}
			baseSum += val.Amount
		}
		if p.free != v[15] {
			t.Fatalf("line %d: free after = %d, want %d", i+1, p.free, v[15])
		}
		if baseSum+p.free != freeUSD || acctUsed["a0"] > left0 || acctUsed["a1"] > left1 {
			t.Fatalf("line %d: conservation violated: baseSum=%d freeAfter=%d freeUSD=%d used=%v left=(%d,%d)",
				i+1, baseSum, p.free, freeUSD, acctUsed, left0, left1)
		}
		checked++
	}
	if checked < 60 {
		t.Fatalf("only checked %d proposal within rows", checked)
	}
	// Verify an unrated amount stays untouched and does not reduce p.free.
	p := &sharing{in: look{Book: saving.Book{Rates: rates}}, free: 500}
	got, err := p.within(money.New(123, "BHD"))
	if err != nil || got != money.New(123, "BHD") || p.free != 500 {
		t.Fatalf("unrated within: got=%v err=%v free=%d", got, err, p.free)
	}
	_ = domain.Goal{}
	_ = goalplan.Goal{}
}

func TestProposalWithinDoesNotStarveLaterGoalOnConvertDownRemainder(t *testing.T) {
	// Base JPY, 1 USD = 150 JPY, Free = 1 JPY:
	// Goal 1 (USD account) converts 1 JPY down to $0.00, so p.free must remain 1 JPY and
	// Goal 2 (JPY account) receives that 1 JPY instead of 0.
	rate150, err := money.NewRate(150, 1)
	if err != nil {
		t.Fatal(err)
	}
	rates := currency.Rates{Base: "JPY", Rates: map[string]money.Rate{"USD": rate150}}
	p := &sharing{
		in:   look{Book: saving.Book{Rates: rates}},
		left: map[string]int64{"a-usd": 10000, "a-jpy": 1},
		free: 1,
	}
	g1, err := p.within(money.New(500, "USD"))
	if err != nil {
		t.Fatal(err)
	}
	if g1 != money.New(0, "USD") || p.free != 1 {
		t.Fatalf("goal 1: got %v, free=%d, want 0 USD and free=1", g1, p.free)
	}
	g2, err := p.within(money.New(1, "JPY"))
	if err != nil {
		t.Fatal(err)
	}
	if g2 != money.New(1, "JPY") || p.free != 0 {
		t.Fatalf("goal 2: got %v, free=%d, want 1 JPY and free=0", g2, p.free)
	}
}
