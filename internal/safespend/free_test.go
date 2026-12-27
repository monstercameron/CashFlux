// SPDX-License-Identifier: MIT

package safespend

import (
	"math"
	"math/rand/v2"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
)

func TestUntil(t *testing.T) {
	day := func(m time.Month, d int) time.Time { return time.Date(2026, m, d, 0, 0, 0, 0, time.UTC) }
	for today, want := range map[time.Time]time.Time{
		day(3, 18).Add(22 * time.Hour): day(3, 31), day(3, 31): day(3, 31), day(2, 1): day(2, 28), day(12, 31): day(12, 31),
	} {
		if got := Until(today); !got.Equal(want) {
			t.Errorf("%s: %s", today, got)
		}
	}
}

// vectors reads a table that formal/lean/generate/SafeSpend.lean wrote: numbers, with a word in one column.
func vectors(t *testing.T, file string, word int, check func(line, word string, n []int64)) {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join("..", "..", "formal", "lean", "vectors", file))
	if err != nil {
		t.Fatal(err)
	}
	for line := range strings.Lines(string(raw)) {
		text, n := "", []int64(nil)
		for i, field := range strings.Split(strings.TrimSpace(line), "\t") {
			if i == word {
				text = field
				continue
			}
			v, err := strconv.ParseInt(field, 10, 64)
			if err != nil {
				t.Fatal(err)
			}
			n = append(n, v)
		}
		check(line, text, n)
	}
}

// TestJudgeMatchesTheProvedModel compares with formal/lean/CashFlux/SafeSpend.lean, where it is
// proved that nothing is free to spend while overdrawn accounts, bills or goals are uncovered.
func TestJudgeMatchesTheProvedModel(t *testing.T) {
	seen := map[Verdict]int{}
	vectors(t, "verdicts.tsv", 6, func(line, word string, n []int64) {
		got, err := Parts{Cash: n[0], Overdrawn: n[1], Bills: n[2], Aside: n[3], Goals: n[4], Keep: n[5]}.Judge()
		if want := (Judgement{Verdict: Verdict(word), Left: n[6], Kept: n[7], Lacking: n[8]}); err != nil || got != want {
			t.Fatalf("%q: %+v, %v", line, got, err)
		}
		seen[got.Verdict]++
	})
	for _, verdict := range []Verdict{Free, Spent, KeepShort, GoalsShort, AsideShort, Short} {
		if seen[verdict] < 20 {
			t.Errorf("%s was compared only %d times", verdict, seen[verdict])
		}
	}
	for _, p := range []Parts{{Cash: math.MinInt64, Bills: 1}, {Cash: math.MinInt64 + 1, Bills: 1, Goals: 1}, {Cash: math.MinInt64}, {Cash: -5, Aside: math.MaxInt64}} {
		if _, err := p.Judge(); err == nil {
			t.Errorf("%+v does not fit and was not refused", p)
		}
	}
}

func TestWhatAnAccountKeepsMatchesTheProvedModel(t *testing.T) {
	vectors(t, "kept-aside.tsv", -1, func(line, _ string, n []int64) {
		if got := aside(n[0], n[1]); got != n[2] {
			t.Fatalf("%q: %d", line, got)
		}
	})
}

// An account of the cash holds money for a goal and the household keeps an amount as well: both are taken
// off, and no cent twice.
func TestNoCentIsTakenOffTwice(t *testing.T) {
	short := 0
	vectors(t, "each-cent-once.tsv", -1, func(line, _ string, n []int64) {
		h := household()
		h.Accounts = []domain.Account{holds("elsewhere", domain.TypeChecking, usd(n[0])), holds("savings", domain.TypeSavings, usd(n[1]))}
		h.Goals = []domain.Goal{aim("trip", 1e9, time.Time{}, there("savings", usd(n[2])))}
		if n[3] > 0 {
			h.Recurring = []domain.Recurring{{ID: "rent", Label: "Rent", Amount: usd(-n[3]), Cadence: domain.CadenceMonthly, NextDue: march(25), AccountID: "elsewhere"}}
		}
		h.Keep = usd(n[4])
		got := answer(t, h)
		if got.Aside != n[5] || got.Kept != n[6] || got.Left != n[7] || got.Lacking != n[8] {
			t.Fatalf("%q: %+v", line, got)
		}
		if got.Verdict == KeepShort {
			short++
		}
	})
	if short < 20 {
		t.Errorf("only %d times less stays than was asked for", short)
	}
}

// The lines on Home add up to the cash, and say how much is missing for what.
func TestTheLinesAddUpToTheCash(t *testing.T) {
	random := rand.New(rand.NewPCG(5, 37))
	for range 3000 {
		p := Parts{Cash: random.Int64N(1e9) - 1e8, Overdrawn: random.Int64N(2) * random.Int64N(2e8), Late: random.Int64N(1e8), Bills: random.Int64N(5e8), Aside: random.Int64N(3e8), Goals: random.Int64N(1e8), Planned: random.Int64N(1e8), Keep: random.Int64N(2) * random.Int64N(2e8)}
		if random.IntN(4) == 0 {
			p.Cash = p.Overdrawn + p.Late + p.Bills + p.Aside + p.Goals + p.Planned + p.Keep
		}
		got, err := p.Judge()
		if err != nil || got.Left+got.Kept+p.Overdrawn+p.Late+p.Bills+p.Aside+p.Goals+p.Planned != p.Cash {
			t.Fatalf("%+v: %+v, %v", p, got, err)
		}
		bills := p.Overdrawn + p.Late + p.Bills
		all := bills + p.Aside + p.Goals + p.Planned
		if (got.Verdict == Free) != (got.Left > 0) || (got.Verdict == Short) != (bills > p.Cash) || (got.Verdict == AsideShort) != (bills <= p.Cash && p.Cash < bills+p.Aside) ||
			(got.Verdict == KeepShort) != (all <= p.Cash && p.Cash < all+p.Keep) || (got.Lacking == 0) != (all+p.Keep <= p.Cash) || got.Left < 0 && all <= p.Cash {
			t.Fatalf("%+v: %+v", p, got)
		}
	}
}
