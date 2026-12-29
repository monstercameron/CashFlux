// SPDX-License-Identifier: MIT
package budgetview

import (
	"time"

	"github.com/monstercameron/CashFlux/internal/untracked"
)

// TrackScanMonths is the sheet's history window, in calendar months.
const TrackScanMonths = 12

// TrackRow combines a scanned candidate with a user's unsaved edits.
type TrackRow struct {
	Cand     untracked.Candidate
	Include  bool
	Amount   int64
	BudgetID string
	Raise    bool
}

// ResolveTrackRowsForPeriod preselects only categories active on or after
// periodStart (when non-zero), so historical 12-month categories outside the
// selected month are never preselected by default (#96).
func ResolveTrackRowsForPeriod(cands []untracked.Candidate, edits map[string]TrackRow, periodStart time.Time) []TrackRow {
	rows := make([]TrackRow, 0, len(cands))
	for _, c := range cands {
		include := periodStart.IsZero() || !c.LastSeen.Before(periodStart)
		r := TrackRow{Cand: c, Include: include, Amount: c.SuggestMinor, Raise: true}
		if e, ok := edits[c.CategoryID]; ok {
			r.Include, r.Amount, r.BudgetID, r.Raise = e.Include, e.Amount, e.BudgetID, e.Raise
		}
		rows = append(rows, r)
	}
	return rows
}

// TrackPreview is the consequence shown before applying the sheet.
type TrackPreview struct {
	Effect    untracked.Effect
	RiskNames []string
}
