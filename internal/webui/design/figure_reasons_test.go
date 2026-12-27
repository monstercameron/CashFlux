// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package design

import (
	"strconv"
	"strings"
	"testing"

	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/CashFlux/internal/money"
)

// At 768 px "$1,212,222,400.00" and "+$237,650,000.00" ran into each other. Large amounts now stand below
// each other until there is room, and usual ones side by side as before.
func TestLargeAmountsOfReasonsNeedMoreRoom(t *testing.T) {
	const tablet = 674.0 / 16 // how wide the steps are at 768 px, in rem
	for _, c := range []struct {
		from, saved, owed int64
		beside            bool
	}{{12122224, 2376500, -971520, true}, {121222240000, 23765000000, -9715200000, false}} {
		amount := func(cents int64) money.Money { return money.New(cents, "USD") }
		o := ReasonsOpts{From: rx.Const(Reason{Name: "Jul 1", Amount: amount(c.from)}), To: rx.Const(Reason{Name: "Today", Amount: amount(c.from + c.saved + c.owed)}),
			Reasons: rx.Const([]Reason{{ID: "a", Name: "Debt paid off", Amount: amount(c.saved)}, {ID: "b", Name: "New debt", Amount: amount(c.owed)}, {ID: "c", Name: "Money you kept", Amount: amount(0)}})}
		size, err := strconv.ParseFloat(strings.TrimSuffix(o.room(rx.Untracked()), "rem"), 64)
		if err != nil {
			t.Fatal(err)
		}
		if beside := tablet >= 42*size; beside != c.beside {
			t.Errorf("%d: side by side is %v at 768 px (room %v)", c.from, beside, size)
		}
	}
}
