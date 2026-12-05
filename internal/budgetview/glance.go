// SPDX-License-Identifier: MIT

package budgetview

import (
	"github.com/monstercameron/CashFlux/internal/budgeting"
	"github.com/monstercameron/CashFlux/internal/money"
)

// GlanceTone classifies one row in the compressed adherence table.
type GlanceTone string

const (
	GlanceToneOnTrack GlanceTone = "ok"
	GlanceToneRisk    GlanceTone = "risk"
	GlanceToneNear    GlanceTone = "near"
	GlanceToneOver    GlanceTone = "over"
)

// GlanceRow is the pure-Go presentation model for one ultra-compressed
// adherence-scanning row on /budgets.
type GlanceRow struct {
	ID               string
	Title            string
	SpentText        string
	LimitText        string
	DeltaAmount      money.Money
	IsOver           bool
	CarriedShortfall bool
	Percent          int
	PercentLabel     string
	BarWidth         int
	PaceMarkerPct    int
	Tone             GlanceTone
	StatusKey        string
	HasError         bool
}

// BuildGlanceRow translates a budgeting.Status into a single-line adherence row.
// Pure Go, zero syscall/js, deterministic and unit-tested.
func BuildGlanceRow(s budgeting.Status, title string, paceOver bool, paceMarkerPct int) GlanceRow {
	row := GlanceRow{
		ID:       s.Budget.ID,
		Title:    title,
		HasError: s.Error != nil,
	}
	if row.HasError {
		row.Tone = GlanceToneRisk
		row.StatusKey = "bud2.cantCalculate"
		return row
	}
	row.SpentText = FormatMoney(s.Spent)
	row.LimitText = FormatMoney(s.Limit)
	if s.Limit.Amount <= 0 && !s.Budget.TrackingOnly {
		// Available funds started at or below zero after rollover carry (#226):
		// label the carried deficit instead of showing a misleading "100%" next
		// to $0.00 current-month spending.
		row.CarriedShortfall = true
		row.LimitText = FormatMoney(s.Limit) + " carried"
		row.Percent = 0
		row.PercentLabel = "Shortfall"
		row.BarWidth = 100
	} else {
		row.Percent = s.Percent
		if row.Percent < 0 {
			row.Percent = 0
		}
		row.BarWidth = row.Percent
		if row.BarWidth > 100 {
			row.BarWidth = 100
		}
	}
	if paceMarkerPct > 0 && paceMarkerPct < 100 {
		row.PaceMarkerPct = paceMarkerPct
	}
	if s.Remaining.Amount < 0 {
		row.IsOver = true
		row.DeltaAmount = money.New(-s.Remaining.Amount, s.Remaining.Currency)
	} else {
		row.DeltaAmount = s.Remaining
	}
	switch {
	case s.State == budgeting.StateOver && s.Budget.IsSaving():
		row.Tone = GlanceToneNear
		row.StatusKey = "bc4b2.needsFunding"
	case s.State == budgeting.StateOver:
		row.Tone = GlanceToneOver
		row.StatusKey = "budgetsGlance.statusOver"
	case s.State == budgeting.StateNear:
		row.Tone = GlanceToneNear
		row.StatusKey = "budgetsGlance.statusNear"
	case paceOver:
		row.Tone = GlanceToneRisk
		row.StatusKey = "budgetsGlance.statusRisk"
	default:
		row.Tone = GlanceToneOnTrack
		row.StatusKey = "budgetsGlance.statusOnTrack"
	}
	return row
}
