// SPDX-License-Identifier: MIT

package figures

import (
	"fmt"
	"maps"
	"slices"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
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

// Money that comes back after a month is over lowers what that month cost, as on every page, and leaves the
// balance at its end alone. A refund that is still to come is not known on either day.
func TestARefundAfterTheMonth(t *testing.T) {
	r := records()
	r.Data.Now = on(time.December, 22)
	r.Data.Transactions = append(slices.Clone(r.Data.Transactions),
		entry("buy", "cash", "food", on(time.October, 20), usd(-10_000)), entry("buy2", "cash", "food", on(time.October, 21), usd(-1_000)),
		entry("back", "cash", "food", on(time.December, 5), usd(4_000)), entry("ahead", "cash", "food", on(time.December, 30), usd(500)))
	linked := r
	linked.Links = []domain.TxnLink{domain.RefundLink("buy", "back", on(time.December, 5)), domain.RefundLink("buy2", "ahead", on(time.December, 5))}
	window := Window{Today: on(time.October, 31), From: on(time.October, 1), To: on(time.October, 31)}
	without, with := read(t, r, window), read(t, linked, window)
	for name, less := range map[string]int64{"expense": 40, "assistant_spend_mtd": 40, "report_top_payee_spend": 40, "net_worth": 0, "assets": 0, "income": 0} {
		a, errA := without.Value(name)
		b, errB := with.Value(name)
		if errA != nil || errB != nil {
			t.Fatalf("%s: %v, %v", name, errA, errB)
		}
		if got := a.Float() - b.Float(); got != float64(less) {
			t.Errorf("%s: %v without the refund and %v with it, want %d less", name, a.Float(), b.Float(), less)
		}
	}
}
