// SPDX-License-Identifier: MIT

package recurdiscover

import (
	"fmt"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/leanvectors"
)

// The amounts come from the Lean model in formal/lean/CashFlux/FoundCosts.lean: the usual amount is never beyond what
// was paid, one odd payment does not change it, and after a change of the price it is one from after the change.
func TestWhatAFoundPaymentCostsMatchesTheProvedModel(t *testing.T) {
	kinds := map[string]int{}
	for i, line := range leanvectors.Lines(t, "found-costs.tsv") {
		f := strings.Split(line, "\t")
		var amounts []int64
		var dates []time.Time
		for k, text := range strings.Fields(f[0]) {
			amount, err := strconv.ParseInt(text, 10, 64)
			if err != nil {
				t.Fatal(err)
			}
			amounts, dates = append(amounts, amount), append(dates, time.Date(2026, time.January, 1+k, 0, 0, 0, 0, time.UTC))
		}
		kind, cost, before := "none", analyzeCost(amounts, dates), 0
		if cost.coherent {
			kind = cost.model.Kind.String()
		}
		step := PriceStep{}
		if cost.model.Step != nil {
			step = *cost.model.Step
			before = step.At.Day() - 1
		}
		m := cost.model
		got := fmt.Sprint(kind, m.Typical, m.LowMinor, m.HighMinor, m.ToleranceMinor, step.FromMinor, step.ToMinor, before)
		want := fmt.Sprint(append([]any{f[1]}, numbersOf(t, f[2:])...)...)
		if got != want {
			t.Errorf("line %d, %s: got %s, the model has %s", i+1, f[0], got, want)
		}
		kinds[kind]++
	}
	for _, kind := range []string{"fixed", "banded", "stepped", "none"} {
		if kinds[kind] < 25 {
			t.Errorf("only %d lines of the kind %s", kinds[kind], kind)
		}
	}
}

func numbersOf(t *testing.T, fields []string) []any {
	t.Helper()
	out := make([]any, len(fields))
	for i, text := range fields {
		n, err := strconv.ParseInt(text, 10, 64)
		if err != nil {
			t.Fatal(err)
		}
		out[i] = n
	}
	return out
}
