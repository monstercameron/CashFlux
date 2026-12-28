// SPDX-License-Identifier: MIT

package budgetview

import (
	"strconv"
	"time"

	"github.com/monstercameron/CashFlux/internal/budgeting"
	"github.com/monstercameron/CashFlux/internal/categorytree"
	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
)

// EntryBudgetImpactInput supplies the inputs for previewing how an in-progress
// expense affects its matching category budget (#152, #153, #154).
type EntryBudgetImpactInput struct {
	Budgets         []domain.Budget
	Categories      []domain.Category
	Recurring       []domain.Recurring
	Ledger          budgeting.NettedLedger
	Rates           currency.Rates
	Base            string
	WeekStart       time.Weekday
	HouseholdMethod budgeting.Methodology
	CategoryID      string
	EntryAmount     money.Money
	EntryDate       time.Time
	Now             time.Time
}

// EntryBudgetImpact is the deterministic budget-impact preview for Add Expense.
type EntryBudgetImpact struct {
	Found           bool
	BudgetName      string
	PeriodLabel     string
	IsCurrentPeriod bool
	Currency        string
	LeaveMinor      int64
	Over            bool
	Unavailable     bool
}

// PreviewEntryBudgetImpact evaluates the matching spending budget for the
// period containing EntryDate (including rollover carry and adjustments, #152,
// #154) and converts EntryAmount from the account currency to the budget
// currency (#153).
func PreviewEntryBudgetImpact(in EntryBudgetImpactInput) EntryBudgetImpact {
	if in.CategoryID == "" || in.EntryAmount.Amount <= 0 {
		return EntryBudgetImpact{}
	}
	base := in.Base
	if base == "" {
		base = in.Rates.Base
	}
	if base == "" {
		base = "USD"
	}
	now := in.Now
	if now.IsZero() {
		now = time.Now()
	}
	anchor := in.EntryDate
	if anchor.IsZero() {
		anchor = now
	}
	for _, b := range in.Budgets {
		if b.IsSaving() {
			continue
		}
		covers := categorytree.DescendantsOfAll(in.Categories, b.TrackedCategoryIDs())
		if !b.TracksCategory(in.CategoryID) && !covers[in.CategoryID] {
			continue
		}
		bs, be := budgeting.RangeOn(b, anchor, in.WeekStart, time.Time{})
		// Evaluate full period spend (rollover carry + boosts + posted spend) so
		// the preview matches the saved budget state (#152, #154).
		evalNow := be
		if !now.Before(be) {
			evalNow = now
		}
		view := budgeting.EvaluateViewBudget(b, budgeting.ViewInput{
			Ledger:          &in.Ledger,
			Categories:      in.Categories,
			Recurring:       in.Recurring,
			Rates:           in.Rates,
			Base:            base,
			HouseholdMethod: in.HouseholdMethod,
			Period:          budgeting.ResolveViewPeriod(bs, be, evalNow, in.WeekStart, time.Time{}),
		})
		if view.Error != nil {
			continue
		}
		st := view.Status
		leaveCur := st.Remaining.Currency
		if leaveCur == "" {
			leaveCur = base
		}
		entryAmt := in.EntryAmount
		if entryAmt.Currency == "" {
			entryAmt.Currency = base
		}
		converted, err := in.Rates.Convert(entryAmt, leaveCur)
		if err != nil {
			return EntryBudgetImpact{
				Found:       true,
				BudgetName:  b.Name,
				PeriodLabel: formatImpactPeriod(b.Period, bs, now),
				Currency:    leaveCur,
				Unavailable: true,
			}
		}
		leaveMinor := st.Remaining.Amount - converted.Amount
		curStart, curEnd := budgeting.RangeOn(b, now, in.WeekStart, time.Time{})
		isCurrent := bs.Equal(curStart) && be.Equal(curEnd)
		return EntryBudgetImpact{
			Found:           true,
			BudgetName:      b.Name,
			PeriodLabel:     formatImpactPeriod(b.Period, bs, now),
			IsCurrentPeriod: isCurrent,
			Currency:        leaveCur,
			LeaveMinor:      leaveMinor,
			Over:            leaveMinor < 0,
		}
	}
	return EntryBudgetImpact{}
}

func formatImpactPeriod(p domain.Period, periodStart, now time.Time) string {
	switch p {
	case domain.PeriodYearly:
		return periodStart.Format("2006")
	case domain.PeriodQuarterly:
		q := (int(periodStart.Month())-1)/3 + 1
		return "Q" + strconv.Itoa(q) + " " + periodStart.Format("2006")
	default:
		if periodStart.Year() == now.Year() && periodStart.Month() == now.Month() {
			return "this month"
		}
		return periodStart.Format("January 2006")
	}
}
