// SPDX-License-Identifier: MIT

package budgetview

import (
	"fmt"
	"time"

	"github.com/monstercameron/CashFlux/internal/budgeting"
	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
)

// NextMonthRow is one budget line in the Plan next month ceiling planner (#118, #168).
// CurrentLimitMinor and ProposedMinor are always on a common monthly-equivalent
// basis in Currency so mixed cadences (weekly/monthly/quarterly/annual) fit
// cleanly under a single monthly ceiling.
type NextMonthRow struct {
	BudgetID           string
	CategoryID         string
	Name               string
	Currency           string
	Period             domain.Period
	NativeCurrentMinor int64
	LastActualMinor    int64
	CurrentLimitMinor  int64
	ProposedMinor      int64
	Locked             bool
	IsNew              bool
}

// UnbudgetedChoice tracks how the user wants to handle one unbudgeted expense
// category (or uncategorized spend, #229) from last month inside the next-month
// planner (#196).
type UnbudgetedChoice struct {
	CategoryID    string
	Name          string
	ActualMinor   int64
	Uncategorized bool
	// Action is "leave" (default, visibly uncovered), "include" (promoted to an
	// editable row and created as a new budget on Apply), or "skip" (one-off).
	Action string
}

// NativeProposedMinor converts the row's monthly-equivalent ProposedMinor into
// the budget's native cadence for persistence (#168).
func (r NextMonthRow) NativeProposedMinor() int64 {
	if r.Period == "" || r.Period == domain.PeriodMonthly {
		return r.ProposedMinor
	}
	conv, err := budgeting.PeriodEquivalent(money.New(r.ProposedMinor, r.Currency), domain.PeriodMonthly, r.Period)
	if err != nil {
		return r.ProposedMinor
	}
	return conv.Amount
}

// ProjectedMonthlyMinor returns the exact monthly-equivalent amount that
// persists after converting ProposedMinor to the budget's native cadence and
// normalizing back to monthly (#168).
func (r NextMonthRow) ProjectedMonthlyMinor() int64 {
	if r.Period == "" || r.Period == domain.PeriodMonthly {
		return r.ProposedMinor
	}
	native := r.NativeProposedMinor()
	back, err := budgeting.PeriodEquivalent(money.New(native, r.Currency), r.Period, domain.PeriodMonthly)
	if err != nil {
		return r.ProposedMinor
	}
	return back.Amount
}

// NextMonthPlan holds the interactive draft for planning a destination month
// under a fixed spending ceiling with lockable allocations.
type NextMonthPlan struct {
	SourceMonth           time.Time
	DestMonth             time.Time
	Currency              string
	CeilingMinor          int64
	UnbudgetedActualMinor int64
	Unbudgeted            []UnbudgetedChoice
	Rows                  []NextMonthRow
}

// NextMonthSummary reports the two independent comparisons required by #118/#168:
// proposed vs last month's total eligible actual (including unbudgeted), and
// proposed vs the chosen monthly ceiling, plus the exact projected monthly plan.
type NextMonthSummary struct {
	LastActualTotal       int64
	CurrentTotal          int64
	ProposedTotal         int64
	ProjectedMonthlyTotal int64
	LockedTotal           int64
	UnlockedTotal         int64
	// VsLastActual is ProposedTotal - LastActualTotal (negative = spending less).
	VsLastActual int64
	// LeftToAllocate is CeilingMinor - ProposedTotal (positive = room left, negative = over ceiling).
	LeftToAllocate int64
	// UnlockedRoom is CeilingMinor - LockedTotal (what unlocked categories share).
	UnlockedRoom int64
}

// Summarize computes the live totals and both independent comparisons.
func (p NextMonthPlan) Summarize() NextMonthSummary {
	s := NextMonthSummary{LastActualTotal: p.UnbudgetedActualMinor}
	for _, r := range p.Rows {
		s.LastActualTotal += r.LastActualMinor
		s.CurrentTotal += r.CurrentLimitMinor
		s.ProposedTotal += r.ProposedMinor
		s.ProjectedMonthlyTotal += r.ProjectedMonthlyMinor()
		if r.Locked {
			s.LockedTotal += r.ProposedMinor
		} else {
			s.UnlockedTotal += r.ProposedMinor
		}
	}
	s.VsLastActual = s.ProposedTotal - s.LastActualTotal
	s.LeftToAllocate = p.CeilingMinor - s.ProposedTotal
	s.UnlockedRoom = p.CeilingMinor - s.LockedTotal
	return s
}

// Amounts returns the planned amount of every budget whose monthly figure changed, by id, in the
// budget's own cadence and currency. Zero is a plan too: no money for that month (#177).
func (p NextMonthPlan) Amounts(existing []domain.Budget, rates currency.Rates) (map[string]money.Money, error) {
	rows := make(map[string]NextMonthRow, len(p.Rows))
	for _, row := range p.Rows {
		rows[row.BudgetID] = row
	}
	amounts := map[string]money.Money{}
	for _, b := range existing {
		row, ok := rows[b.ID]
		if !ok || row.ProposedMinor < 0 || row.ProposedMinor == row.CurrentLimitMinor {
			continue
		}
		b = b.WithBaseCurrency(rates.Base)
		if row.Currency == "" {
			row.Currency = b.Limit.Currency
		}
		row.Period = b.Period
		amount, err := rates.Convert(money.New(row.NativeProposedMinor(), row.Currency), b.Limit.Currency)
		if err != nil {
			return nil, fmt.Errorf("plan %q: %w", b.Name, err)
		}
		amounts[b.ID] = amount
	}
	return amounts, nil
}
