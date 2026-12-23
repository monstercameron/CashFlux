// SPDX-License-Identifier: MIT

package aicost

import (
	"fmt"
	"math"
	"os"
	"strings"
	"testing"

	"github.com/monstercameron/CashFlux/internal/money"
)

// vectors reads what formal/lean/generate/AssistantCost.lean worked out.
func vectors(t *testing.T, name string, columns int) [][]int64 {
	t.Helper()
	raw, err := os.ReadFile("../../formal/lean/vectors/" + name)
	if err != nil {
		t.Fatal(err)
	}
	var out [][]int64
	for _, line := range strings.Split(strings.TrimSpace(string(raw)), "\n") {
		row := make([]int64, columns)
		for i, field := range strings.Split(line, "\t") {
			if _, err := fmt.Sscan(field, &row[i]); err != nil {
				t.Fatalf("%q: %v", line, err)
			}
		}
		out = append(out, row)
	}
	return out
}

func TestCostsAreTheProvedOnes(t *testing.T) {
	for _, v := range vectors(t, "ai-cost.tsv", 6) {
		got, err := Tokens(v[0], v[1], v[2], v[3])
		if err != nil || got != v[4] || Cents(got) != money.New(v[5], "USD") {
			t.Fatalf("%v: %d, %v, %v", v, got, Cents(got), err)
		}
	}
	for _, v := range vectors(t, "ai-limit.tsv", 6) {
		left, fits := LeftCents(v[0], v[1], v[2]), Fits(v[0], v[1], v[2], v[3])
		if left != money.New(v[4], "USD") || fits != (v[5] == 1) {
			t.Fatalf("%v: %v is left, and it fits: %v", v, left, fits)
		}
	}
}

func TestCostsThatAreTooLarge(t *testing.T) {
	for _, price := range [][2]int64{{math.MaxInt64, 0}, {0, math.MaxInt64}, {math.MaxInt64 / 2, math.MaxInt64 / 2}} {
		if _, err := Tokens(price[0], price[1], 2, 2); err == nil {
			t.Errorf("%+v", price)
		}
	}
}
