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
// proved that nothing is free to spend while bills or goals are uncovered.
func TestJudgeMatchesTheProvedModel(t *testing.T) {
	seen := map[Verdict]int{}
	vectors(t, "verdicts.tsv", 4, func(line, word string, n []int64) {
		verdict, left, lacking, err := Parts{Cash: n[0], Bills: n[1], Aside: n[2], Goals: n[3]}.Judge()
		if err != nil || string(verdict) != word || left != n[4] || lacking != n[5] {
			t.Fatalf("%q: %s, %d, %d, %v", line, verdict, left, lacking, err)
		}
		seen[verdict]++
	})
	for _, verdict := range []Verdict{Free, Spent, GoalsShort, AsideShort, Short} {
		if seen[verdict] < 20 {
			t.Errorf("%s was compared only %d times", verdict, seen[verdict])
		}
	}
	for _, p := range []Parts{{Cash: math.MinInt64, Bills: 1}, {Cash: math.MinInt64 + 1, Bills: 1, Goals: 1}, {Cash: math.MinInt64}, {Cash: -5, Aside: math.MaxInt64}} {
		if _, _, _, err := p.Judge(); err == nil {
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

// The lines on Home add up to the cash, and say how much is missing for what.
func TestTheLinesAddUpToTheCash(t *testing.T) {
	random := rand.New(rand.NewPCG(5, 37))
	for range 3000 {
		p := Parts{Cash: random.Int64N(1e9) - 1e8, Late: random.Int64N(1e8), Bills: random.Int64N(5e8), Aside: random.Int64N(3e8), Goals: random.Int64N(1e8), Planned: random.Int64N(1e8)}
		if random.IntN(4) == 0 {
			p.Cash = p.Late + p.Bills + p.Aside + p.Goals + p.Planned
		}
		verdict, left, lacking, err := p.Judge()
		if err != nil || left+p.Late+p.Bills+p.Aside+p.Goals+p.Planned != p.Cash {
			t.Fatalf("%+v: %d is left, %v", p, left, err)
		}
		bills := p.Late + p.Bills
		if (verdict == Free) != (left > 0) || (verdict == Short) != (bills > p.Cash) || (verdict == AsideShort) != (bills <= p.Cash && p.Cash < bills+p.Aside) || (lacking == 0) != (left >= 0) {
			t.Fatalf("%+v: %s, %d is left, %d is missing", p, verdict, left, lacking)
		}
	}
}
