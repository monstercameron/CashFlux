// SPDX-License-Identifier: MIT
package budgetview

import (
	"strconv"
	"strings"
	"time"

	"github.com/monstercameron/CashFlux/internal/dateutil"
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

// EncodeTrackRow encodes one row in the existing atom format.
func EncodeTrackRow(catID string, r TrackRow) string {
	b := func(v bool) string {
		if v {
			return "1"
		}
		return "0"
	}
	return catID + "~" + b(r.Include) + "~" + strconv.FormatInt(r.Amount, 10) + "~" + r.BudgetID + "~" + b(r.Raise)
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

// BudgetTitle includes the category only when it adds information to the name.
func BudgetTitle(name, category string) string {
	switch {
	case name == "":
		return category
	case category != "" && !strings.EqualFold(category, name):
		return name + " \u00b7 " + category
	default:
		return name
	}
}

// CandidateDate formats the optional last-seen date on a tracked row.
func CandidateDate(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return dateutil.FormatDate(t)
}

// TrackScanRange preserves the historical calendar-month lookback from the end.
func TrackScanRange(end time.Time) time.Time { return dateutil.AddMonths(end, -TrackScanMonths) }
