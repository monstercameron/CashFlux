// SPDX-License-Identifier: MIT

package transactions

import (
	"cmp"
	"slices"
	"strings"
	"time"

	"github.com/monstercameron/CashFlux/internal/counted"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
)

// find returns the matches within the days given, the newest first. A transfer whose sides both match
// is there once, as the side the money left.
func (f *filter) find(within func(time.Time) bool) ([]hit, error) {
	hits, _, err := f.findTwo(within, nil)
	return hits, err
}

// findTwo collects matches for two date windows in a single pass over the transactions table,
// applying transfer-side deduplication and newest-first sorting independently to each window.
func (f *filter) findTwo(first, second func(time.Time) bool) ([]hit, []hit, error) {
	out1, out2, _, err := f.findBuckets(first, second, nil)
	return out1, out2, err
}

// bucket is what one window of days finds.
type bucket struct {
	within  func(time.Time) bool
	hits    []hit
	count   int
	arrives map[string]bool // the sides of transfers in it, and whether the money came in there
}

func (b *bucket) has(t time.Time) bool { return b.within != nil && b.within(t) }

func (b *bucket) side(id string, arrives bool) {
	if b.arrives == nil {
		b.arrives = make(map[string]bool)
	}
	b.arrives[id] = arrives
}

// findBuckets collects matches for up to two sorted windows plus an optional unsorted count-only
// window (used for Page.Elsewhere) in a single pass over the transactions table.
func (f *filter) findBuckets(first, second, countOnly func(time.Time) bool) ([]hit, []hit, int, error) {
	one, two, rest := bucket{within: first}, bucket{within: second}, bucket{within: countOnly}
	if err := f.b.eachTxn(func(t domain.Transaction) error {
		in1, in2, in3 := one.has(t.Date), two.has(t.Date), rest.has(t.Date)
		if !in1 && !in2 && !in3 {
			return nil
		}
		h, ok, err := f.hitOf(t, in1 || in2)
		if err != nil || !ok {
			return err
		}
		if in1 {
			one.hits = append(one.hits, h)
		}
		if in2 {
			two.hits = append(two.hits, h)
		}
		if in3 {
			rest.count++
		}
		if t.IsTransfer() {
			arrives := f.b.arrives(t)
			if in1 {
				one.side(t.ID, arrives)
			}
			if in2 {
				two.side(t.ID, arrives)
			}
			if in3 {
				rest.side(t.ID, arrives)
			}
		}
		return nil
	}); err != nil {
		return nil, nil, 0, err
	}
	for id := range rest.arrives {
		twice, err := f.shownAsOther(id, rest.arrives)
		if err != nil {
			return nil, nil, 0, err
		}
		if twice {
			rest.count--
		}
	}
	for _, b := range []*bucket{&one, &two} {
		if err := f.finishHits(b); err != nil {
			return nil, nil, 0, err
		}
	}
	return one.hits, two.hits, rest.count, nil
}

// hitOf reports whether a transaction matches, and as what. Without show the hit itself is only worked
// out when matching needs it.
func (f *filter) hitOf(t domain.Transaction, show bool) (hit, bool, error) {
	if fits, err := f.fits(t); err != nil || !fits {
		return hit{}, false, err
	}
	if !show && !f.byLine() && f.view.Min == nil && f.view.Max == nil {
		return hit{}, true, nil
	}
	entry, err := f.b.count(t)
	if err != nil {
		return hit{}, false, err
	}
	h := hit{Transaction: t, entry: entry}
	if f.byLine() {
		part, ok, err := entry.Of(func(l counted.Line) bool { return f.line(t, l) })
		if err != nil || !ok {
			return hit{}, false, err
		}
		h.entry, h.part = part, len(part.Lines) < len(entry.Lines)
	}
	ok, err := f.amount(h)
	return h, ok, err
}

// shownAsOther reports whether a transfer is among the matches as the side the money left, too.
func (f *filter) shownAsOther(id string, arrives map[string]bool) (bool, error) {
	if !arrives[id] {
		return false, nil
	}
	other, ok, err := f.b.otherSideID(id)
	if err != nil || !ok {
		return false, err
	}
	otherArrives, found := arrives[other]
	return found && !otherArrives, nil
}

// finishHits leaves out the second sides of transfers and sorts the rest, the newest first.
func (f *filter) finishHits(b *bucket) error {
	if len(b.arrives) > 0 {
		var failed error
		b.hits = slices.DeleteFunc(b.hits, func(h hit) bool {
			if failed != nil || !h.IsTransfer() {
				return false
			}
			var twice bool
			twice, failed = f.shownAsOther(h.ID, b.arrives)
			return twice
		})
		if failed != nil {
			return failed
		}
	}
	b.hits = sortHitsNewestFirst(b.hits)
	return nil
}

func sortHitsNewestFirst(out []hit) []hit {
	if len(out) < 2 {
		return out
	}
	type sortKey struct {
		day   time.Time
		id    string
		index int
	}
	keys := make([]sortKey, len(out))
	for i := range out {
		keys[i] = sortKey{
			day:   dateutil.CalendarDayUTC(out[i].Date),
			id:    out[i].ID,
			index: i,
		}
	}
	slices.SortFunc(keys, func(a, b sortKey) int {
		if c := b.day.Compare(a.day); c != 0 {
			return c
		}
		if c := strings.Compare(a.id, b.id); c != 0 {
			return c
		}
		return cmp.Compare(a.index, b.index)
	})
	sorted := make([]hit, len(out))
	for i, k := range keys {
		sorted[i] = out[k.index]
	}
	return sorted
}
