// SPDX-License-Identifier: MIT

package afford

import (
	"math"
	"os"
	"strconv"
	"strings"
	"testing"
)

// The figures come from the Lean model.
func TestAskMatchesTheProvedModel(t *testing.T) {
	raw, err := os.ReadFile("../../formal/lean/vectors/purchase.tsv")
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(string(raw)), "\n")
	if len(lines) < 1000 {
		t.Fatalf("%d lines", len(lines))
	}
	for _, line := range lines {
		f := strings.Split(line, "\t")
		n := make([]int64, len(f))
		for i := range f {
			if n[i], err = strconv.ParseInt(f[i], 10, 64); err != nil {
				t.Fatal(err)
			}
		}
		q := Question{Now: n[0], Usual: n[1], Keep: n[2], Goals: []Goal{{Each: n[3], Left: n[3] * n[4], Wait: int(n[9])}}, Price: n[5], Months: int(n[6])}
		a, err := Ask(q)
		if err != nil || a.Have != n[7] || int64(a.First) != n[8] || int64(a.Next) != n[10] {
			t.Fatalf("%+v = %+v, %v, want %d, month %d and month %d", q, a, err, n[7], n[8], n[10])
		}
		if a.Now+a.Usual-a.Goals-a.Keep != a.Have || a.Have-q.Price != a.Left || a.Fits != (a.Left >= 0) {
			t.Fatalf("%+v does not add up: %+v", q, a)
		}
	}
}

// Money that goals ask for before the purchase is not there to spend on it.
func TestGoalsAskUntilTheyAreReached(t *testing.T) {
	q := Question{Price: 100000, Now: 40000, Usual: 30000, Goals: []Goal{{Each: 20000, Left: 50000}, {Each: 0, Left: 900}}, Months: 2}
	a, err := Ask(q)
	if err != nil {
		t.Fatal(err)
	}
	if want := (Answer{Now: 40000, Usual: 60000, Goals: 40000, Have: 60000, Left: -40000, First: 4, Next: 4}); a != want {
		t.Errorf("got %+v, want %+v", a, want)
	}
	for months, asked := range map[int]int64{0: 0, 1: 20000, 3: 50000, 1200: 50000} {
		q.Months = months
		if a, err := Ask(q); err != nil || a.Goals != asked {
			t.Errorf("after %d months goals asked for %d, %v, want %d", months, a.Goals, err, asked)
		}
	}
	if a, err := Ask(Question{Goals: []Goal{{Each: math.MaxInt64, Left: 5}}, Months: 12}); err != nil || a.Goals != 5 {
		t.Errorf("a goal asks for more than it needs: %+v, %v", a, err)
	}
	// It fits now, and not any more once the goal has asked for its part, until that is reached.
	q = Question{Price: 40000, Now: 45000, Usual: 10000, Goals: []Goal{{Each: 20000, Left: 40000, Wait: 1}}, Months: 3}
	if a, err := Ask(q); err != nil || a.Fits || a.Goals != 40000 || a.First != 0 || a.Next != 4 {
		t.Errorf("a goal that starts later: %+v, %v", a, err)
	}
}
