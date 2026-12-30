// SPDX-License-Identifier: MIT

package allocation

import (
	"fmt"
	"strconv"
	"strings"
	"testing"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/kernelread/saving"
	"github.com/monstercameron/CashFlux/internal/leanvectors"
	"github.com/monstercameron/CashFlux/internal/money"
)

var allocModelCodes = []string{"USD", "EUR", "JPY", "KWD", "VND", "KRW", "COP"}

func allocModelRates(t *testing.T) currency.Rates {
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

func parseAllocInts(t *testing.T, line string) []int64 {
	t.Helper()
	parts := strings.Split(line, "\t")
	out := make([]int64, len(parts))
	for i, p := range parts {
		n, err := strconv.ParseInt(p, 10, 64)
		if err != nil {
			t.Fatalf("parse %q: %v", p, err)
		}
		out[i] = n
	}
	return out
}

func TestDivideMatchesTheProvedModel(t *testing.T) {
	checked := 0
	for i, line := range leanvectors.Lines(t, "goal-sharing-allocate.tsv") {
		v := parseAllocInts(t, line)
		if v[0] != 0 {
			continue
		}
		if len(v) != 33 {
			t.Fatalf("line %d: got %d fields, want 33", i+1, len(v))
		}
		amount := v[1]
		split := Each
		if v[2] == 1 {
			split = Order
		}
		places := make([]candidate, 4)
		fixed := map[string]int64{}
		for j := range 4 {
			off := 3 + 6*j
			id := fmt.Sprintf("p%d", j)
			places[j] = candidate{
				Place: Place{ID: id, Score: int(v[off+2])},
				first: v[off],
				most:  v[off+1],
				rank:  int(v[off+3]),
			}
			if v[off+4] == 1 {
				fixed[id] = v[off+5]
			}
		}
		gets, rest, over, err := divide(amount, places, fixed, split)
		if err != nil {
			t.Fatalf("line %d: divide error: %v", i+1, err)
		}
		wantGets := []int64{v[27], v[28], v[29], v[30]}
		wantRest, wantOver := v[31], v[32]
		if rest != wantRest || over != wantOver {
			t.Fatalf("line %d: rest=%d over=%d, want rest=%d over=%d", i+1, rest, over, wantRest, wantOver)
		}
		var sum int64
		for j := range 4 {
			if gets[j] != wantGets[j] {
				t.Fatalf("line %d place %d: gets=%v, want %v", i+1, j, gets, wantGets)
			}
			sum += gets[j]
			if _, isFixed := fixed[places[j].ID]; !isFixed {
				if gets[j] > places[j].most {
					t.Fatalf("line %d place %d: gets %d > most %d", i+1, j, gets[j], places[j].most)
				}
				if rest > 0 && gets[j] != places[j].most {
					t.Fatalf("line %d place %d: rest=%d > 0 but gets %d != most %d", i+1, j, rest, gets[j], places[j].most)
				}
			}
		}
		if sum+rest != amount+over {
			t.Fatalf("line %d: conservation broken: %d + %d != %d + %d", i+1, sum, rest, amount, over)
		}
		checked++
	}
	if checked < 150 {
		t.Fatalf("only checked %d divide rows", checked)
	}
}

func TestScoreMatchesTheProvedModel(t *testing.T) {
	checked := 0
	for i, line := range leanvectors.Lines(t, "goal-sharing-allocate.tsv") {
		v := parseAllocInts(t, line)
		if v[0] != 1 {
			continue
		}
		if len(v) != 12 {
			t.Fatalf("line %d: got %d fields, want 12", i+1, len(v))
		}
		lines := []Line{
			{ByInterest, int(v[1]), int(v[2])},
			{BySafe, int(v[3]), int(v[4])},
			{ByAccess, int(v[5]), int(v[6])},
			{ByDebt, int(v[7]), int(v[8])},
			{ByGoal, int(v[9]), int(v[10])},
		}
		got := score(lines)
		if got != int(v[11]) || got < 0 || got > 100 {
			t.Fatalf("line %d: score = %d, want %d", i+1, got, v[11])
		}
		checked++
	}
	if checked < 40 {
		t.Fatalf("only checked %d score rows", checked)
	}
}

func TestEnoughAndGiveMatchTheProvedModel(t *testing.T) {
	b := &book{Book: saving.Book{Rates: allocModelRates(t)}}
	checked := 0
	for i, line := range leanvectors.Lines(t, "goal-sharing-convert.tsv") {
		v := parseAllocInts(t, line)
		if v[0] != 0 {
			continue
		}
		fromCode, toCode := allocModelCodes[v[1]], allocModelCodes[v[2]]
		lacksAmt, giveAmt, wantEnough, wantBack, wantArrives := v[3], v[4], v[7], v[8], v[9]
		lacks := money.New(lacksAmt, fromCode)
		gotEnough, err := b.enough(lacks, toCode)
		if err != nil {
			t.Fatalf("line %d enough(%v, %s): %v", i+1, lacks, toCode, err)
		}
		if gotEnough != wantEnough {
			t.Fatalf("line %d enough(%v, %s) = %d, want %d", i+1, lacks, toCode, gotEnough, wantEnough)
		}
		back, err := b.Rates.Convert(money.New(gotEnough, toCode), fromCode)
		if err != nil || back.Amount != wantBack || back.Amount < lacksAmt {
			t.Fatalf("line %d enough back = %v (%v), want %d (>= %d)", i+1, back, err, wantBack, lacksAmt)
		}
		c := candidate{
			Place:  Place{ID: "goal:g", Kind: Goal, Lacks: &lacks},
			code:   fromCode,
			enough: gotEnough,
			most:   gotEnough,
		}
		if err := b.give(&c, giveAmt, toCode); err != nil {
			t.Fatalf("line %d give(%d %s): %v", i+1, giveAmt, toCode, err)
		}
		if c.Arrives == nil || c.Arrives.Amount != wantArrives || c.Arrives.Amount > lacksAmt {
			t.Fatalf("line %d give arrives = %v, want %d (<= %d)", i+1, c.Arrives, wantArrives, lacksAmt)
		}
		checked++
	}
	if checked < 180 {
		t.Fatalf("only checked %d enough/give rows", checked)
	}
}
