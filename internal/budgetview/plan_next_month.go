// SPDX-License-Identifier: MIT

package budgetview

import (
	"fmt"
	"strings"
	"time"

	"github.com/monstercameron/CashFlux/internal/budgeting"
	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
)

// ParsePlannerAmount validates a user-typed ceiling or proposed row amount in
// the Plan next month dialog (#176). Blank, negative, and nonnumeric values
// return a plain-English error message so Apply stays blocked until fixed.
func ParsePlannerAmount(raw string, decimals int) (int64, string) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return 0, "Enter an amount (0 or more)."
	}
	if strings.HasPrefix(s, "-") || strings.HasPrefix(s, "−") {
		return 0, "Amount cannot be negative."
	}
	parsed, err := money.ParseMinor(s, decimals)
	if err != nil {
		return 0, "Enter a valid number."
	}
	if parsed < 0 {
		return 0, "Amount cannot be negative."
	}
	return parsed, ""
}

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

// UncoveredActualMinor returns last month's unbudgeted outlays that are still
// left unbudgeted (not included in the plan and not marked skip-once) (#196).
func (p NextMonthPlan) UncoveredActualMinor() int64 {
	if len(p.Unbudgeted) == 0 {
		return p.UnbudgetedActualMinor
	}
	var sum int64
	for _, u := range p.Unbudgeted {
		if u.Action == "" || u.Action == "leave" {
			sum += u.ActualMinor
		}
	}
	return sum
}

// SetUnbudgetedAction updates an unbudgeted category's disposition ("include",
// "leave", or "skip"), promoting it into or removing it from Rows while keeping
// UnbudgetedActualMinor free of double-counting (#196).
func (p NextMonthPlan) SetUnbudgetedAction(categoryID, action string) NextMonthPlan {
	if action != "include" && action != "leave" && action != "skip" {
		action = "leave"
	}
	unb := append([]UnbudgetedChoice(nil), p.Unbudgeted...)
	rows := append([]NextMonthRow(nil), p.Rows...)
	newRowID := "new:" + categoryID
	for i := range unb {
		if unb[i].CategoryID != categoryID {
			continue
		}
		if unb[i].Uncategorized && action == "include" {
			action = "leave"
		}
		wasIncluded := unb[i].Action == "include"
		unb[i].Action = action
		if action == "include" && !wasIncluded {
			rows = append(rows, NextMonthRow{
				BudgetID:        newRowID,
				CategoryID:      unb[i].CategoryID,
				Name:            unb[i].Name,
				Currency:        p.Currency,
				Period:          domain.PeriodMonthly,
				LastActualMinor: unb[i].ActualMinor,
				ProposedMinor:   unb[i].ActualMinor,
				IsNew:           true,
			})
			p.UnbudgetedActualMinor -= unb[i].ActualMinor
			if p.UnbudgetedActualMinor < 0 {
				p.UnbudgetedActualMinor = 0
			}
		} else if action != "include" && wasIncluded {
			filtered := rows[:0]
			for _, r := range rows {
				if r.BudgetID != newRowID {
					filtered = append(filtered, r)
				}
			}
			rows = filtered
			p.UnbudgetedActualMinor += unb[i].ActualMinor
		}
		break
	}
	p.Unbudgeted = unb
	p.Rows = rows
	return p
}

// NewBudgetsToCreate builds new monthly domain.Budget records for every
// unbudgeted category the user chose to include in the destination month (#196).
func (p NextMonthPlan) NewBudgetsToCreate(idFn func() string) []domain.Budget {
	var out []domain.Budget
	for _, r := range p.Rows {
		if !r.IsNew || r.CategoryID == "" || r.ProposedMinor <= 0 {
			continue
		}
		ccy := r.Currency
		if ccy == "" {
			ccy = p.Currency
		}
		out = append(out, domain.Budget{
			ID:         idFn(),
			Name:       r.Name,
			Scope:      domain.ScopeShared,
			OwnerID:    domain.GroupOwnerID,
			CategoryID: r.CategoryID,
			Period:     domain.PeriodMonthly,
			Limit:      money.New(r.ProposedMinor, ccy),
		})
	}
	return out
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

// FitUnlockedToCeiling scales only unlocked rows proportionally so their
// persisted monthly-equivalent sum respects CeilingMinor (never exceeding a
// hard ceiling due to weekly/quarterly/annual cadence rounding, #221),
// preserving all locked rows exactly.
func (p NextMonthPlan) FitUnlockedToCeiling() NextMonthPlan {
	sum := p.Summarize()
	if sum.UnlockedRoom < 0 || sum.UnlockedTotal <= 0 {
		return p
	}
	var lockedProj int64
	for _, r := range p.Rows {
		if r.Locked {
			lockedProj += r.ProjectedMonthlyMinor()
		}
	}
	targetUnlockedProj := p.CeilingMinor - lockedProj
	if targetUnlockedProj < 0 {
		return p
	}
	rows := append([]NextMonthRow(nil), p.Rows...)
	var projAssigned int64
	monthlyIdx := -1
	lastUnlocked := -1
	for i := range rows {
		if rows[i].Locked {
			continue
		}
		lastUnlocked = i
		if rows[i].Period == "" || rows[i].Period == domain.PeriodMonthly {
			if monthlyIdx < 0 || rows[i].ProposedMinor > rows[monthlyIdx].ProposedMinor {
				monthlyIdx = i
			}
		}
		scaled, err := money.MulDiv(rows[i].ProposedMinor, targetUnlockedProj, sum.UnlockedTotal, money.RoundHalfAwayFromZero)
		if err != nil {
			return p
		}
		rows[i].ProposedMinor = max(scaled, 0)
		// Snap non-monthly rows to their exact round-trip monthly equivalent so
		// displayed ProposedMinor and persisted ProjectedMonthlyMinor agree (#221).
		if rows[i].Period != "" && rows[i].Period != domain.PeriodMonthly {
			rows[i].ProposedMinor = rows[i].ProjectedMonthlyMinor()
		}
		projAssigned += rows[i].ProjectedMonthlyMinor()
	}
	// Absorb any residual cents so the hard ceiling is respected and all
	// displayed totals agree. Prefer monthly unlocked rows because 1 cent in
	// ProposedMinor maps 1:1 to 1 cent in ProjectedMonthlyMinor.
	diff := targetUnlockedProj - projAssigned
	if diff != 0 {
		if monthlyIdx >= 0 && rows[monthlyIdx].ProposedMinor+diff >= 0 {
			rows[monthlyIdx].ProposedMinor += diff
			diff = 0
		} else {
			for i := range rows {
				if diff == 0 {
					break
				}
				if rows[i].Locked || (rows[i].Period != "" && rows[i].Period != domain.PeriodMonthly) {
					continue
				}
				if diff > 0 {
					rows[i].ProposedMinor += diff
					diff = 0
				} else if rows[i].ProposedMinor > 0 {
					take := -diff
					if take > rows[i].ProposedMinor {
						take = rows[i].ProposedMinor
					}
					rows[i].ProposedMinor -= take
					diff += take
				}
			}
		}
	}
	// If no monthly unlocked row could absorb an overshoot (diff < 0), step down
	// unlocked non-monthly rows until projected sum is <= targetUnlockedProj.
	for guard := 0; diff < 0 && lastUnlocked >= 0 && guard < 32; guard++ {
		reduced := false
		for i := range rows {
			if rows[i].Locked || rows[i].ProposedMinor <= 0 {
				continue
			}
			before := rows[i].ProjectedMonthlyMinor()
			next := rows[i].ProposedMinor - 1
			for next >= 0 {
				rows[i].ProposedMinor = next
				after := rows[i].ProjectedMonthlyMinor()
				if after < before {
					rows[i].ProposedMinor = after
					diff += before - after
					reduced = true
					break
				}
				next--
			}
			if diff >= 0 {
				break
			}
		}
		if !reduced {
			break
		}
	}
	p.Rows = rows
	return p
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
