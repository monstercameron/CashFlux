// SPDX-License-Identifier: MIT

package figures

import (
	"fmt"
	"maps"
	"slices"
	"testing"
	"time"
)

// What is entered for a later day is listed and never counted (docs/port/DECISIONS.md, 1). Only the
// figures that say how many entries there are may know about it.
func TestWhatIsEnteredForLaterCountsInNoFigure(t *testing.T) {
	now := records()
	for _, month := range []time.Month{time.September, time.October, time.November} { // so that there are finished months
		now.Data.Transactions = append(now.Data.Transactions,
			entry("in"+month.String(), "cash", "work", on(month, 2), usd(200_000)), entry("out"+month.String(), "cash", "food", on(month, 7), usd(-60_000)))
	}
	later := now
	later.Data.Transactions = slices.Clone(now.Data.Transactions)
	for i, day := range []time.Time{on(time.December, 23), on(time.December, 31), on(time.January, 370)} {
		out, in, card := entry(fmt.Sprint("out", i), "cash", "food", day, usd(-900_000)), entry(fmt.Sprint("in", i), "cash", "work", day, usd(700_000)), entry(fmt.Sprint("card", i), "card", "food", day, usd(-20_000))
		out.Payee, card.Payee = "Holiday", "Holiday"
		later.Data.Transactions = append(later.Data.Transactions, out, in, card)
	}
	listed := []string{"transactions", "txns_unreviewed", "txns_review_queue"}
	for _, window := range []Window{MonthOf(on(time.December, 22)), {Today: on(time.December, 22), From: on(time.January, 1), To: on(time.December, 31)}} {
		without, with := read(t, now, window), read(t, later, window)
		for _, name := range slices.Sorted(maps.Keys(without.BuiltIn)) {
			if a, b := said(without, name), said(with, name); a != b && !slices.Contains(listed, name) {
				t.Errorf("%s: %s, with entries for later %s", name, a, b)
			}
		}
	}
}
