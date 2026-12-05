// SPDX-License-Identifier: MIT

package budgetview

import (
	"github.com/monstercameron/CashFlux/internal/budgeting"
	"github.com/monstercameron/CashFlux/internal/money"
)

// RolloverBreakdown separates a rollover budget's standing base plan, carried
// surplus or shortfall from prior periods, and resulting available amount (or
// remaining deficit) so a positive plan never reads as a negative limit (#95).
type RolloverBreakdown struct {
	Active         bool
	Base           money.Money
	CarryIn        money.Money
	Available      money.Money
	CarryShortfall bool
	Deficit        bool
}

// BuildRolloverBreakdown derives the explicit base / carry-in / available triad
// from an evaluated budgeting.Status.
func BuildRolloverBreakdown(s budgeting.Status) RolloverBreakdown {
	if !s.Budget.Rollover {
		return RolloverBreakdown{}
	}
	carry := s.Rollover.Current.CarryIn
	if carry.Amount == 0 && s.Limit.Amount >= 0 {
		return RolloverBreakdown{}
	}
	base := s.Base
	if base.Currency == "" {
		base = s.Budget.Limit
	}
	return RolloverBreakdown{
		Active:         true,
		Base:           base,
		CarryIn:        carry,
		Available:      s.Limit,
		CarryShortfall: carry.Amount < 0,
		Deficit:        s.Limit.Amount < 0,
	}
}

// DisplayLimitForRow returns the limit shown on the budget row's editable limit
// control. When a carried shortfall pushes a positive rollover plan below zero,
// the row shows the positive base allocation instead of a negative number while
// RolloverBreakdown explains the carried shortfall and resulting deficit.
func DisplayLimitForRow(s budgeting.Status) money.Money {
	if s.Budget.Rollover && s.Limit.Amount < 0 && s.Base.Amount > 0 {
		return s.Base
	}
	return s.Limit
}

// SelectionsChanged reports whether a checkbox selection map differs from its
// saved seed so category/tag editors can show pending-change status clearly (#98).
func SelectionsChanged(current, saved map[string]bool) bool {
	for k, v := range current {
		if v != saved[k] {
			return true
		}
	}
	for k, v := range saved {
		if v != current[k] {
			return true
		}
	}
	return false
}
