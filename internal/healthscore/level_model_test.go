// SPDX-License-Identifier: MIT

package healthscore

import (
	"strconv"
	"strings"
	"testing"

	"github.com/monstercameron/CashFlux/internal/leanvectors"
	"github.com/monstercameron/CashFlux/internal/money"
)

func TestLevelMatchesTheProvedModel(t *testing.T) {
	keys := []string{"savings", "emergency", "debt", "budget", "utilization", "nw-trend"}
	checked := 0
	for idx, line := range leanvectors.Lines(t, "shared-costs-tax.tsv") {
		f := strings.Split(line, "\t")
		if f[0] != "level" {
			continue
		}
		lineNo := idx + 1
		checked++
		kid, _ := strconv.Atoi(f[1])
		val, _ := strconv.Atoi(f[2])
		held, _ := strconv.Atoi(f[3])
		lim, _ := strconv.Atoi(f[4])
		zeroIncDebts := f[5] == "1"
		wantAt, _ := strconv.Atoi(f[6])
		wantGood, _ := strconv.Atoi(f[7])

		m := Measures{
			Kept:     Measure{Value: val},
			Reserve:  Measure{Value: val},
			Payments: Measure{Value: val},
			Cards:    Measure{Value: val},
			Worth:    Measure{Value: val},
			Held:     held,
			Limited:  lim,
		}
		if zeroIncDebts {
			m.Typical.Income = money.Zero("USD")
			m.Debts = []Amount{{ID: "d1"}}
		} else {
			m.Typical.Income = money.New(1000, "USD")
		}
		gotAt, gotGood := Level(keys[kid], m)
		if gotAt != wantAt || gotGood != wantGood {
			t.Fatalf("line %d: Level(%q, val=%d) = (%d, %d), want (%d, %d)",
				lineNo, keys[kid], val, gotAt, gotGood, wantAt, wantGood)
		}
		if gotAt < 0 || gotAt > 100 {
			t.Fatalf("line %d: Level out of [0, 100]: %d", lineNo, gotAt)
		}
	}
	if checked < 36 {
		t.Fatalf("too few level vectors checked: %d", checked)
	}
}
