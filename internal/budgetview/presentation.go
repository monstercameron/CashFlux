// SPDX-License-Identifier: MIT
package budgetview

import (
	"github.com/monstercameron/CashFlux/internal/untracked"
)

// TrackingFooterPresentation is the checklist's count copy and save decision.
type TrackingFooterPresentation struct {
	Count    string
	Disabled bool
}

// TrackRowPresentation supplies formatted inputs and the existing optional hint.
type TrackRowPresentation struct {
	Class, Subtitle, Amount string
	ShowRaise               bool
}

// TrackFooterPresentation contains optional plan and risk warnings.
type TrackFooterPresentation struct{ ToAssign, Risk string }

// AnnualScenarioPresentation supplies scenario tone, status copy and signed delta.
type AnnualScenarioPresentation struct{ Class, StatusClass, Status, Delta string }

// AnnualFooterCell is a column total with its projected tone decided.
type AnnualFooterCell struct {
	Class, Amount string
	Projected     bool
}

// ApplyDisabled returns the bulk sheet's empty-selection decision.
func ApplyDisabled(effect untracked.Effect) bool { return effect.Categories == 0 }
