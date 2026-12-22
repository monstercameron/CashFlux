// SPDX-License-Identifier: MIT

package carduse

import (
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestUseMatchesTheProvedModel(t *testing.T) {
	text, err := os.ReadFile(filepath.Join("..", "..", "formal", "lean", "vectors", "card-use.tsv"))
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(string(text)), "\n")
	if len(lines) < 1000 {
		t.Fatalf("only %d lines", len(lines))
	}
	for _, line := range lines {
		var owed, limit, pay int64
		var percent int
		if _, err := fmt.Sscan(line, &owed, &limit, &percent, &pay); err != nil {
			t.Fatal(err)
		}
		got, ok, err := Percent(owed, limit)
		if err != nil || !ok || got != percent || Pay(owed, limit) != pay {
			t.Errorf("%d of %d: %d%%, pay %d, %v; the model says %d%%, %d", owed, limit, got, Pay(owed, limit), err, percent, pay)
		}
	}
}

func TestUse(t *testing.T) {
	for _, c := range []struct {
		owed, limit int64
		percent     int
		ok          bool
		pay, excess int64
	}{
		{180000, 1000000, 18, true, 0, 0},
		{300000, 1000000, 30, true, 0, 0},
		{300001, 1000000, 31, true, 1, 0}, // 30.0001% is above 30%
		{304999, 1000000, 31, true, 4999, 0},
		{296000, 1000000, 30, true, 0, 0},
		{999999, 1000000, 100, true, 699999, 0},
		{1000001, 1000000, 101, true, 700001, 1},
		{0, 1000000, 0, true, 0, 0},
		{1, 1000000, 1, true, 0, 0},
		{-500, 1000000, 0, true, 0, 0},
		{500, 0, 0, false, 0, 0},
		{500, -1, 0, false, 0, 0},
		{math.MaxInt64, math.MaxInt64, 100, true, 6456360425798343065, 0},
	} {
		percent, ok, err := Percent(c.owed, c.limit)
		if percent != c.percent || ok != c.ok || err != nil {
			t.Errorf("%d of %d: %d%%, %v, %v", c.owed, c.limit, percent, ok, err)
		}
		if got := Pay(c.owed, c.limit); got != c.pay {
			t.Errorf("%d of %d: pay %d, want %d", c.owed, c.limit, got, c.pay)
		}
		if got := Excess(c.owed, c.limit); got != c.excess {
			t.Errorf("%d of %d: %d above the limit", c.owed, c.limit, got)
		}
	}
	if _, _, err := Percent(math.MaxInt64, 1); err == nil {
		t.Error("a percentage that does not fit was taken")
	}
}
