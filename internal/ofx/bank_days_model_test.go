// SPDX-License-Identifier: MIT

package ofx

import (
	"strings"
	"testing"

	"github.com/monstercameron/CashFlux/internal/leanvectors"
)

// The days come from the Lean model in formal/lean/CashFlux/BankDays.lean. It knows the years from 1950 to 2150; the
// files of banks may name others.
func TestTheEightDigitsOfADayMatchTheProvedModel(t *testing.T) {
	checked := 0
	for i, line := range leanvectors.Lines(t, "bank-days.tsv") {
		f := strings.Split(line, "\t")
		if f[0] != "digits" || f[1] < "19500101" || f[1] > "21501231" {
			continue
		}
		for _, clock := range []string{"", "120000", "235959.999[-5:EST]"} {
			got := "-"
			if day, err := ParseDay(f[1] + clock); err == nil {
				got = day.Format("2006-1-2")
			}
			if got != f[2] {
				t.Errorf("line %d, %s%s: got %s, the model has %s", i+1, f[1], clock, got, f[2])
			}
		}
		checked++
	}
	if checked < 50 {
		t.Errorf("%d days, want at least 50", checked)
	}
}
