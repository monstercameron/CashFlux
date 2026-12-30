// SPDX-License-Identifier: MIT

package healthscore

import (
	"cmp"
	"maps"
	"slices"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
)

type yearMonth struct {
	year  int
	month time.Month
}

func monthOf(t time.Time) yearMonth {
	y, m, _ := t.Date()
	return yearMonth{y, m}
}

func (a yearMonth) cmp(b yearMonth) int {
	return cmp.Or(cmp.Compare(a.year, b.year), cmp.Compare(a.month, b.month))
}

type monthSpan struct {
	ym         yearMonth
	start, end int
}

// monthIndex stores transactions >= since in one contiguous slice grouped by calendar month,
// so any whole-month window [start, end) is returned as a zero-copy subslice.
type monthIndex struct {
	since time.Time
	flat  []domain.Transaction
	spans []monthSpan // sorted by ym
}

func buildMonthIndex(txns []domain.Transaction, since time.Time) *monthIndex {
	rows, total := map[yearMonth][]int{}, 0
	for i := range txns {
		if d := txns[i].Date; since.IsZero() || !d.Before(since) {
			ym := monthOf(d)
			rows[ym] = append(rows[ym], i)
			total++
		}
	}
	idx := &monthIndex{since: since, flat: make([]domain.Transaction, 0, total)}
	for _, ym := range slices.SortedFunc(maps.Keys(rows), yearMonth.cmp) {
		for _, i := range rows[ym] {
			idx.add(ym, &txns[i])
		}
	}
	return idx
}

// add puts a transaction at the end. The months have to come in order.
func (idx *monthIndex) add(ym yearMonth, t *domain.Transaction) {
	if n := len(idx.spans); n == 0 || idx.spans[n-1].ym != ym {
		idx.spans = append(idx.spans, monthSpan{ym: ym, start: len(idx.flat)})
	}
	idx.flat = append(idx.flat, *t)
	idx.spans[len(idx.spans)-1].end = len(idx.flat)
}

// covers reports whether everything from start on is in the index.
func (idx *monthIndex) covers(start time.Time) bool {
	return idx != nil && (idx.since.IsZero() || !start.Before(idx.since))
}

func (idx *monthIndex) between(start, end time.Time) []domain.Transaction {
	if !end.After(start) {
		return nil
	}
	lo, _ := idx.find(start)
	hi, found := idx.find(end)
	if found && !isMonthStart(end) {
		hi++
	}
	if lo >= hi {
		return nil
	}
	rows := idx.flat[idx.spans[lo].start:idx.spans[hi-1].end]
	if isMonthStart(start) && isMonthStart(end) {
		return rows
	}
	return within(rows, start, end)
}

// find returns where the month of a day is among the spans, or would be.
func (idx *monthIndex) find(day time.Time) (at int, found bool) {
	return slices.BinarySearchFunc(idx.spans, monthOf(day), func(s monthSpan, ym yearMonth) int { return s.ym.cmp(ym) })
}

func isMonthStart(t time.Time) bool {
	return t.Day() == 1 && t.Hour() == 0 && t.Minute() == 0 && t.Second() == 0 && t.Nanosecond() == 0
}
