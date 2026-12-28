// SPDX-License-Identifier: MIT

package statement

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/monstercameron/CashFlux/internal/leanvectors"
)

func modelNumbers(t *testing.T, text string) []int64 {
	t.Helper()
	var out []int64
	for _, word := range strings.Fields(text) {
		n, err := strconv.ParseInt(word, 10, 64)
		if err != nil {
			t.Fatal(err)
		}
		out = append(out, n)
	}
	return out
}

// The directions come from the Lean model in formal/lean/CashFlux/BalanceSteps.lean: in a file without gaps no line gets
// a wrong one, and the first line that was booked gets none without the balance before it.
func TestTheDirectionByTheBalancesMatchesTheProvedModel(t *testing.T) {
	read, silent := 0, 0
	for i, line := range leanvectors.Lines(t, "balance-steps.tsv") {
		f := strings.Split(line, "\t")
		reading := Reading{Layout: NoLayout(), Debt: f[0] == "1"}
		if f[1] != "-" {
			reading.Opening = &modelNumbers(t, f[1])[0]
		}
		var entries []entry
		balances := modelNumbers(t, f[3])
		for k, size := range modelNumbers(t, f[2]) {
			entries = append(entries, entry{number: k + 1, size: size, readable: true, balance: balances[k], balanced: true})
		}
		got := "-"
		if ways := (reader{Reading: reading, decimals: 2}).steps(slices.Clone(entries)); ways != nil {
			said := make([]string, len(entries))
			for k, e := range entries {
				said[k] = fmt.Sprint(ways[e.number])
			}
			got = strings.Join(said, " ")
			read++
		} else {
			silent++
		}
		if got != f[4] {
			t.Errorf("line %d, %q: got %s, the model has %s", i+1, f[:4], got, f[4])
		}
	}
	if read < 300 || silent < 30 {
		t.Errorf("%d files read and %d not, which shows little", read, silent)
	}
}
