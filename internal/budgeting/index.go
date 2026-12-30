// SPDX-License-Identifier: MIT

package budgeting

import (
	"time"

	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
)

// PeriodSpan identifies a half-open [Start, End) transaction window.
type PeriodSpan struct {
	Start, End time.Time
}

func normalizeSpan(s PeriodSpan) PeriodSpan {
	return PeriodSpan{Start: s.Start.UTC().Round(0), End: s.End.UTC().Round(0)}
}

// PeriodIndex holds pre-sliced transaction windows built in a single pass over the ledger.
// Each slice keeps the exact order and entries of transactionsInPeriod for its span.
type PeriodIndex struct {
	bySpan map[PeriodSpan][]domain.Transaction
}

// BuildPeriodIndex partitions txns into all requested spans in a single pass over txns.
func BuildPeriodIndex(txns []domain.Transaction, spans []PeriodSpan) *PeriodIndex {
	if len(spans) == 0 {
		return nil
	}
	bySpan := make(map[PeriodSpan][]domain.Transaction, len(spans))
	unique := make([]PeriodSpan, 0, len(spans))
	for _, raw := range spans {
		s := normalizeSpan(raw)
		if _, seen := bySpan[s]; seen {
			continue
		}
		bySpan[s] = nil
		unique = append(unique, s)
	}
	// Count first so each slice is allocated once, then fill all spans in a single pass.
	rows := make([]int, len(unique))
	for i := range txns {
		d := txns[i].Date
		for at, s := range unique {
			if dateutil.InRange(d, s.Start, s.End) {
				rows[at]++
			}
		}
	}
	for at, s := range unique {
		if rows[at] > 0 {
			bySpan[s] = make([]domain.Transaction, 0, rows[at])
		}
	}
	for i := range txns {
		d := txns[i].Date
		for _, s := range unique {
			if dateutil.InRange(d, s.Start, s.End) {
				bySpan[s] = append(bySpan[s], txns[i])
			}
		}
	}
	return &PeriodIndex{bySpan: bySpan}
}

func (idx *PeriodIndex) lookup(start, end time.Time) ([]domain.Transaction, bool) {
	if idx == nil {
		return nil, false
	}
	txns, ok := idx.bySpan[normalizeSpan(PeriodSpan{Start: start, End: end})]
	return txns, ok
}
