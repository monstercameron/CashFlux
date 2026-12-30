// SPDX-License-Identifier: MIT

package budgetview

import (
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
