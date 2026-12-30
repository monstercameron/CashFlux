// SPDX-License-Identifier: MIT

package transactions

import (
	"cmp"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/monstercameron/CashFlux/internal/counted"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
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
	within   func(time.Time) bool
	found    hitList
	hits     []hit // found, once finishHits has put it in order
	count    int
	arrives  map[string]bool   // the sides of transfers in it, and whether the money came in there
	sideAcct map[string]string // account id of each transfer side in arrives
	unrated  map[string]string
	unArr    map[string]bool
	unAcct   map[string]string
}

// hitList collects matches in pieces, because a hit is large and one growing list would copy all of them
// over and over.
type hitList struct {
	pieces [][]hit
	count  int
}

func (l *hitList) add(h hit) {
	last := len(l.pieces) - 1
	if last < 0 || len(l.pieces[last]) == cap(l.pieces[last]) {
		l.pieces = append(l.pieces, make([]hit, 0, min(max(l.count, 16), 512)))
		last++
	}
	l.pieces[last] = append(l.pieces[last], h)
	l.count++
}

func (b *bucket) has(t time.Time) bool { return b.within != nil && b.within(t) }

func (b *bucket) side(id, accountID string, arrives bool) {
	if b.arrives == nil {
		b.arrives = make(map[string]bool)
		b.sideAcct = make(map[string]string)
	}
	b.arrives[id] = arrives
	b.sideAcct[id] = accountID
}

func (b *bucket) missRate(t domain.Transaction, arrives bool) {
	if b.unrated == nil {
		b.unrated = make(map[string]string)
	}
	b.unrated[t.ID] = t.Amount.Currency
	if t.IsTransfer() {
		if b.unArr == nil {
			b.unArr = make(map[string]bool)
			b.unAcct = make(map[string]string)
		}
		b.unArr[t.ID] = arrives
		b.unAcct[t.ID] = t.AccountID
	}
}

// findBuckets collects matches for up to two sorted windows plus an optional unsorted count-only
// window (used for Page.Elsewhere) in a single pass over the transactions table.
func (f *filter) findBuckets(first, second, countOnly func(time.Time) bool) ([]hit, []hit, int, error) {
	one, two, rest := bucket{within: first}, bucket{within: second}, bucket{within: countOnly}
	seen := 0
	if err := f.b.eachTxn(func(t *domain.Transaction) error {
		if seen++; seen&511 == 0 {
			if err := kernel.Turn(f.b.r); err != nil {
				return err
			}
		}
		in1, in2, in3 := one.has(t.Date), two.has(t.Date), rest.has(t.Date)
		if !in1 && !in2 && !in3 {
			return nil
		}
		h, ok, unrated, err := f.hitOf(*t, in1 || in2)
		if err != nil {
			return err
		}
		if unrated && in1 {
			one.missRate(*t, t.IsTransfer() && f.b.arrives(*t))
		}
		if !ok {
			return nil
		}
		if in1 {
			one.found.add(h)
		}
		if in2 {
			two.found.add(h)
		}
		if in3 {
			rest.count++
		}
		if t.IsTransfer() {
			arrives := f.b.arrives(*t)
			if in1 {
				one.side(t.ID, t.AccountID, arrives)
			}
			if in2 {
				two.side(t.ID, t.AccountID, arrives)
			}
			if in3 {
				rest.side(t.ID, t.AccountID, arrives)
			}
		}
		return nil
	}); err != nil {
		return nil, nil, 0, err
	}
	for id := range rest.arrives {
		twice, err := f.shownAsOther(id, rest.arrives, rest.sideAcct)
		if err != nil {
			return nil, nil, 0, err
		}
		if twice {
			rest.count--
		}
	}
	if err := f.finishUncompared(&one); err != nil {
		return nil, nil, 0, err
	}
	for _, b := range []*bucket{&one, &two} {
		if err := kernel.Turn(f.b.r); err != nil {
			return nil, nil, 0, err
		}
		if err := f.finishHits(b); err != nil {
			return nil, nil, 0, err
		}
	}
	return one.hits, two.hits, rest.count, nil
}

// finishUncompared counts entries hidden by Min/Max for lack of an exchange rate, deduplicating
// paired transfer legs so each transfer counts once.
func (f *filter) finishUncompared(one *bucket) error {
	if len(one.unrated) == 0 {
		return nil
	}
	missing := map[string]bool{}
	for id, code := range one.unrated {
		if _, isXfer := one.unArr[id]; isXfer {
			if twice, err := f.shownAsOther(id, one.unArr, one.unAcct); err != nil {
				return err
			} else if twice {
				continue
			}
		}
		f.uncompared++
		missing[code] = true
	}
	f.uncomparedMissing = slices.Sorted(maps.Keys(missing))
	return nil
}

// hitOf reports whether a transaction matches, and as what. Without show the hit itself is only worked
// out when matching needs it. unrated is true when Min or Max hid it for want of an exchange rate.
func (f *filter) hitOf(t domain.Transaction, show bool) (hit, bool, bool, error) {
	if fits, err := f.fits(t); err != nil || !fits {
		return hit{}, false, false, err
	}
	if !show && !f.byLine() && f.view.Min == nil && f.view.Max == nil {
		return hit{}, true, false, nil
	}
	entry, err := f.b.count(t)
	if err != nil {
		return hit{}, false, false, err
	}
	h := hit{Transaction: t, entry: entry}
	if f.byLine() {
		part, ok, err := entry.Of(func(l counted.Line) bool { return f.line(t, entry.Kind, l) })
		if err != nil || !ok {
			return hit{}, false, false, err
		}
		h.entry, h.part = part, len(part.Lines) < len(entry.Lines)
	}
	ok, unrated, err := f.amount(h)
	return h, ok, unrated, err
}

// shownAsOther reports whether a transfer is already represented among the matches by its other
// side. Normally the outgoing side represents the pair and the arriving side is dropped. When both
// sides share the same arrives flag (for instance an unconverted positive_owed debt whose
// flow-signed payment looks outgoing), keep the non-liability side (or lower ID on a tie) so the
// transfer is still listed and counted once.
func (f *filter) shownAsOther(id string, arrives map[string]bool, accts map[string]string) (bool, error) {
	other, ok, err := f.b.otherSideID(id)
	if err != nil || !ok {
		return false, err
	}
	otherArrives, found := arrives[other]
	if !found {
		return false, nil
	}
	if arrives[id] != otherArrives {
		return arrives[id], nil
	}
	mine, theirs := f.b.account[accts[id]], f.b.account[accts[other]]
	if mine.IsLiability() != theirs.IsLiability() {
		return mine.IsLiability(), nil
	}
	return id > other, nil
}

// finishHits leaves out the second sides of transfers and sorts the rest, the newest first.
func (f *filter) finishHits(b *bucket) error {
	type sortKey struct {
		day time.Time
		hit *hit
	}
	keys := make([]sortKey, 0, b.found.count)
	for _, piece := range b.found.pieces {
		for i := range piece {
			h := &piece[i]
			if h.IsTransfer() {
				if twice, err := f.shownAsOther(h.ID, b.arrives, b.sideAcct); err != nil {
					return err
				} else if twice {
					continue
				}
			}
			keys = append(keys, sortKey{day: dateutil.CalendarDayUTC(h.Date), hit: h})
		}
	}
	slices.SortStableFunc(keys, func(a, b sortKey) int {
		return cmp.Or(b.day.Compare(a.day), strings.Compare(a.hit.ID, b.hit.ID))
	})
	if len(keys) == 0 {
		return nil
	}
	b.hits = make([]hit, len(keys))
	for i, k := range keys {
		b.hits[i] = *k.hit
	}
	return nil
}
