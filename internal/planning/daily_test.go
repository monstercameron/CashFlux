// SPDX-License-Identifier: MIT

package planning

import (
	"errors"
	"math"
	"os"
	"strconv"
	"strings"
	"testing"

	"github.com/monstercameron/CashFlux/internal/money"
)

// The figures come from the Lean model.
func TestDailyMatchesTheProvedModel(t *testing.T) {
	raw, err := os.ReadFile("../../formal/lean/vectors/daily.tsv")
	if err != nil {
		t.Fatal(err)
	}
	number := func(s string) int64 {
		n, err := strconv.ParseInt(s, 10, 64)
		if err != nil {
			t.Fatal(err)
		}
		return n
	}
	lines := strings.Split(strings.TrimSpace(string(raw)), "\n")
	if len(lines) < 1000 {
		t.Fatalf("%d lines", len(lines))
	}
	for _, line := range lines {
		f := strings.Split(line, "\t")
		var balances []int64
		for _, balance := range strings.Split(f[2], ",") {
			balances = append(balances, number(balance))
		}
		if got, err := Daily(balances, number(f[0]), int(number(f[1]))); err != nil || got != number(f[3]) {
			t.Fatalf("%s\n got %d, %v", line, got, err)
		}
	}
}

func TestShareMatchesTheProvedModel(t *testing.T) {
	raw, err := os.ReadFile("../../formal/lean/vectors/share.tsv")
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(string(raw)), "\n")
	if len(lines) < 1000 {
		t.Fatalf("%d lines", len(lines))
	}
	for _, line := range lines {
		var f [3]int64
		for i, field := range strings.Split(line, "\t") {
			if f[i], err = strconv.ParseInt(field, 10, 64); err != nil {
				t.Fatal(err)
			}
		}
		if got, err := Share(f[0], int(f[1])); err != nil || got != f[2] {
			t.Fatalf("%s\n got %d, %v", line, got, err)
		}
	}
	if _, err := Share(1, -1); !errors.Is(err, ErrInvalidAssumption) {
		t.Error(err)
	}
	if _, err := Share(math.MaxInt64, 60); !errors.Is(err, money.ErrOverflow) {
		t.Error(err)
	}
}

// The day that matters can come after the next income: $754 on a later day are less than the $1,000 to
// keep, however much there is before it.
func TestALaterDayHoldsSpendingBack(t *testing.T) {
	if got, err := Daily([]int64{383215, 383215, 900000, 75400, 500000}, 100000, 2); err != nil || got != 0 {
		t.Errorf("%d, %v", got, err)
	}
	if got, err := Daily([]int64{383215, 383215, 900000, 120001, 500000}, 100000, 2); err != nil || got != 10000 {
		t.Errorf("%d, %v", got, err)
	}
}

func TestDailyWithoutAnAnswer(t *testing.T) {
	if _, err := Daily(nil, 0, 1); !errors.Is(err, ErrInvalidAssumption) {
		t.Error(err)
	}
	if _, err := Daily([]int64{1}, 0, 0); !errors.Is(err, ErrInvalidAssumption) {
		t.Error(err)
	}
	if _, err := Daily([]int64{math.MinInt64}, 1, 1); !errors.Is(err, money.ErrOverflow) {
		t.Error(err)
	}
}
