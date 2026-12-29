// SPDX-License-Identifier: MIT

package bills

import (
	"cmp"
	"maps"
	"slices"
	"time"

	"github.com/monstercameron/CashFlux/internal/billmatch"
	"github.com/monstercameron/CashFlux/internal/domain"
)

// DueRef identifies one due date of a recurring bill.
type DueRef struct {
	RecurringID string
	Due         time.Time
}

// Matches says which payments the due dates of bills were matched to. A due date has one payment and a payment
// one due date, but books of an earlier version can have two of either. They stay as they are until a person takes
// one apart, and count once meanwhile.
type Matches struct {
	// ByDue has every due date that was matched, by billmatch.Key, with the payment that counts for it. That is
	// empty when its only payments count for other due dates.
	ByDue map[string]string
	// ByTxn maps each payment that counts for a due date to that due date.
	ByTxn map[string]DueRef
	// Taken has every payment that was matched to anything. None of them is free for another due date.
	Taken map[string]bool
}

// MatchesOf reads them from all links of a household.
func MatchesOf(links []domain.TxnLink) Matches {
	out, twins := Matches{ByDue: map[string]string{}, ByTxn: map[string]DueRef{}, Taken: map[string]bool{}}, false
	refs := map[string]DueRef{}
	for _, link := range links {
		if link.Kind != domain.TxnLinkBillMatch {
			continue
		}
		if item, due, ok := link.OccurrenceRef(); ok {
			key := billmatch.Key(item, due)
			_, again := out.ByDue[key]
			twins = twins || again || out.Taken[link.Primary()]
			out.ByDue[key] = link.Primary()
			refs[key] = DueRef{RecurringID: item, Due: due}
		}
		for _, id := range link.TxnIDs {
			out.Taken[id] = true
		}
	}
	if twins {
		out.choose(links)
	}
	for key, txnID := range out.ByDue {
		if txnID != "" {
			out.ByTxn[txnID] = refs[key]
		}
	}
	return out
}

// choose gives every due date a payment of its own as far as there is one. Those with the fewest payments choose
// first, and the order of the links does not matter.
func (m Matches) choose(links []domain.TxnLink) {
	payments := map[string][]string{}
	for _, link := range links {
		if item, due, ok := link.OccurrenceRef(); ok {
			key := billmatch.Key(item, due)
			payments[key] = append(payments[key], link.Primary())
		}
	}
	keys := slices.SortedFunc(maps.Keys(payments), func(a, b string) int {
		return cmp.Or(cmp.Compare(len(payments[a]), len(payments[b])), cmp.Compare(a, b))
	})
	used := map[string]bool{}
	for _, key := range keys {
		m.ByDue[key] = ""
		slices.Sort(payments[key])
		for _, id := range payments[key] {
			if !used[id] {
				m.ByDue[key], used[id] = id, true
				break
			}
		}
	}
}
