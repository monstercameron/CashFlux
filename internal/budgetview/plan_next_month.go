// SPDX-License-Identifier: MIT

package budgetview

import (
	"math"
	"strings"
	"time"

	"github.com/monstercameron/CashFlux/internal/budgeting"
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
// unbudgeted category the user chose to include in the destination month (#196),
// anchored with EffectiveFrom = DestMonth so historical months stay unchanged (#197).
func (p NextMonthPlan) NewBudgetsToCreate(idFn func() string) []domain.Budget {
	destMonth := time.Date(p.DestMonth.Year(), p.DestMonth.Month(), 1, 0, 0, 0, 0, time.UTC)
	monthKey := destMonth.Format("2006-01-02")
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
			ID:            idFn(),
			Name:          r.Name,
			Scope:         domain.ScopeShared,
			OwnerID:       domain.GroupOwnerID,
			CategoryID:    r.CategoryID,
			Period:        domain.PeriodMonthly,
			Limit:         money.New(r.ProposedMinor, ccy),
			LimitHistory:  map[string]int64{monthKey: r.ProposedMinor},
			EffectiveFrom: destMonth,
			RolloverStart: destMonth,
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
		scaled := int64(math.Round(float64(rows[i].ProposedMinor) * float64(targetUnlockedProj) / float64(sum.UnlockedTotal)))
		if scaled < 0 {
			scaled = 0
		}
		rows[i].ProposedMinor = scaled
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

// ApplyToBudgets produces updated copies of only the budgets whose proposed
// monthly limit changed, converting each monthly figure to the budget's native
// cadence (#168) and recording LimitHistory for DestMonth while preserving the
// source month's historical plan and any shared quarterly/annual period start
// (#170).
func (p NextMonthPlan) ApplyToBudgets(existing []domain.Budget) []domain.Budget {
	byID := make(map[string]NextMonthRow, len(p.Rows))
	for _, r := range p.Rows {
		byID[r.BudgetID] = r
	}
	destMonth := time.Date(p.DestMonth.Year(), p.DestMonth.Month(), 1, 0, 0, 0, 0, time.UTC)
	monthKey := destMonth.Format("2006-01-02")
	srcMonth := p.SourceMonth
	if srcMonth.IsZero() {
		srcMonth = destMonth.AddDate(0, -1, 0)
	}
	srcMonth = time.Date(srcMonth.Year(), srcMonth.Month(), 1, 0, 0, 0, 0, time.UTC)
	srcMonthKey := srcMonth.Format("2006-01-02")

	var updated []domain.Budget
	for _, b := range existing {
		row, ok := byID[b.ID]
		// Allow explicit $0 allocations for the destination month (#177); reject negative.
		if !ok || row.ProposedMinor < 0 || row.ProposedMinor == row.CurrentLimitMinor {
			continue
		}
		if row.Period == "" {
			row.Period = b.Period
		}
		if row.Currency == "" {
			row.Currency = b.Limit.Currency
		}
		nativeProposed := row.NativeProposedMinor()
		if nativeProposed < 0 {
			continue
		}
		next := b
		cp := make(map[string]int64, len(b.LimitHistory)+2)
		hasPriorEntry := false
		for k, v := range b.LimitHistory {
			cp[k] = v
			if k <= srcMonthKey {
				hasPriorEntry = true
			}
		}
		// Preserve historical source-month (and shared non-monthly period start)
		// limit before writing the destination month (#170, #178).
		if !hasPriorEntry {
			priorNative := b.Limit.Amount
			if baseAtSrc, err := budgeting.BudgetBaseAt(b, srcMonth); err == nil && baseAtSrc.Amount >= 0 {
				priorNative = baseAtSrc.Amount
			}
			// Seed at the earlier of srcMonth or the budget's period start containing srcMonth
			// so quarterly/annual periods that span srcMonth keep their original base.
			seedTime := srcMonth
			if ps, _ := budgeting.PeriodRange(b.Period, srcMonth, time.Sunday); !ps.IsZero() && ps.Before(seedTime) {
				seedTime = ps
			}
			cp[seedTime.Format("2006-01-02")] = priorNative
		}
		cp[monthKey] = nativeProposed
		next.LimitHistory = cp
		// Update standing Limit for positive native proposals across all cadences
		// so PutBudgetsAtomicAt(changed, destMonth) persists weekly/quarterly/annual
		// proposals into LimitHistory at destMonth (#222, #223). Keep standing Limit
		// positive when nativeProposed == 0 (ValidateBudget requires Limit > 0
		// unless TrackingOnly); PutBudgetsAtomicAt records the explicit $0 at
		// destMonth in LimitHistory (#177, #225).
		if nativeProposed > 0 {
			next.Limit = money.New(nativeProposed, next.Limit.Currency)
		}
		updated = append(updated, next)
	}
	return updated
}
