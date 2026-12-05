// SPDX-License-Identifier: MIT

package budgetview

import (
	"math"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
)

// NextMonthRow is one budget line in the Plan next month ceiling planner (#118).
type NextMonthRow struct {
	BudgetID         string
	Name             string
	Currency         string
	LastActualMinor  int64
	CurrentLimitMinor int64
	ProposedMinor    int64
	Locked           bool
}

// NextMonthPlan holds the interactive draft for planning a destination month
// under a fixed spending ceiling with lockable allocations.
type NextMonthPlan struct {
	DestMonth    time.Time
	Currency     string
	CeilingMinor int64
	Rows         []NextMonthRow
}

// NextMonthSummary reports the two independent comparisons required by #118:
// proposed vs last month's actual, and proposed vs the chosen ceiling.
type NextMonthSummary struct {
	LastActualTotal int64
	CurrentTotal    int64
	ProposedTotal   int64
	LockedTotal     int64
	UnlockedTotal   int64
	// VsLastActual is ProposedTotal - LastActualTotal (negative = spending less).
	VsLastActual int64
	// LeftToAllocate is CeilingMinor - ProposedTotal (positive = room left, negative = over ceiling).
	LeftToAllocate int64
	// UnlockedRoom is CeilingMinor - LockedTotal (what unlocked categories share).
	UnlockedRoom int64
}

// Summarize computes the live totals and both independent comparisons.
func (p NextMonthPlan) Summarize() NextMonthSummary {
	var s NextMonthSummary
	for _, r := range p.Rows {
		s.LastActualTotal += r.LastActualMinor
		s.CurrentTotal += r.CurrentLimitMinor
		s.ProposedTotal += r.ProposedMinor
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

// SetProposed updates one row's proposed limit if it is unlocked, returning a
// new NextMonthPlan with locked rows preserved untouched.
func (p NextMonthPlan) SetProposed(budgetID string, proposedMinor int64) NextMonthPlan {
	if proposedMinor < 0 {
		proposedMinor = 0
	}
	rows := append([]NextMonthRow(nil), p.Rows...)
	for i := range rows {
		if rows[i].BudgetID == budgetID && !rows[i].Locked {
			rows[i].ProposedMinor = proposedMinor
			break
		}
	}
	p.Rows = rows
	return p
}

// ToggleLock flips a row's lock state, returning an updated NextMonthPlan.
func (p NextMonthPlan) ToggleLock(budgetID string) NextMonthPlan {
	rows := append([]NextMonthRow(nil), p.Rows...)
	for i := range rows {
		if rows[i].BudgetID == budgetID {
			rows[i].Locked = !rows[i].Locked
			break
		}
	}
	p.Rows = rows
	return p
}

// FitUnlockedToCeiling scales only unlocked rows proportionally so their sum
// matches CeilingMinor - LockedTotal (when non-negative), preserving all locked
// rows exactly.
func (p NextMonthPlan) FitUnlockedToCeiling() NextMonthPlan {
	sum := p.Summarize()
	if sum.UnlockedRoom < 0 || sum.UnlockedTotal <= 0 {
		return p
	}
	rows := append([]NextMonthRow(nil), p.Rows...)
	var assigned int64
	lastUnlocked := -1
	for i := range rows {
		if rows[i].Locked {
			continue
		}
		lastUnlocked = i
		scaled := int64(math.Round(float64(rows[i].ProposedMinor) * float64(sum.UnlockedRoom) / float64(sum.UnlockedTotal)))
		if scaled < 0 {
			scaled = 0
		}
		rows[i].ProposedMinor = scaled
		assigned += scaled
	}
	if lastUnlocked >= 0 && assigned != sum.UnlockedRoom {
		diff := sum.UnlockedRoom - assigned
		if rows[lastUnlocked].ProposedMinor+diff >= 0 {
			rows[lastUnlocked].ProposedMinor += diff
		}
	}
	p.Rows = rows
	return p
}

// ApplyToBudgets produces updated copies of only the budgets whose proposed
// limit changed, recording the new base limit in LimitHistory for DestMonth
// without altering rollover settings or other months.
func (p NextMonthPlan) ApplyToBudgets(existing []domain.Budget) []domain.Budget {
	byID := make(map[string]NextMonthRow, len(p.Rows))
	for _, r := range p.Rows {
		byID[r.BudgetID] = r
	}
	monthKey := time.Date(p.DestMonth.Year(), p.DestMonth.Month(), 1, 0, 0, 0, 0, time.UTC).Format("2006-01-02")
	var updated []domain.Budget
	for _, b := range existing {
		row, ok := byID[b.ID]
		if !ok || row.ProposedMinor <= 0 || row.ProposedMinor == row.CurrentLimitMinor {
			continue
		}
		next := b
		if next.LimitHistory == nil {
			next.LimitHistory = make(map[string]int64)
		} else {
			cp := make(map[string]int64, len(next.LimitHistory)+1)
			for k, v := range next.LimitHistory {
				cp[k] = v
			}
			next.LimitHistory = cp
		}
		next.LimitHistory[monthKey] = row.ProposedMinor
		next.Limit = money.New(row.ProposedMinor, next.Limit.Currency)
		updated = append(updated, next)
	}
	return updated
}
