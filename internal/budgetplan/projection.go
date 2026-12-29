// SPDX-License-Identifier: MIT

package budgetplan

import (
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/goalplan"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/smoothing"
)

// Projection is the future-month projection for one year of the annual grid.
// Recurring is per-category projected OUTFLOW (base-currency minor units) from
// bill schedules; GoalsByCategory and GoalsByBudget are projected goal
// contributions keyed by the goal's spending category or, when it has none, by
// the budgets it is associated with. Only months at or after FromMonth carry
// amounts — earlier months are actuals and are left zero, so a caller can safely
// overlay the projection onto real spend without clobbering the past.
type Projection struct {
	Year            int
	FromMonth       int                     // first projected month index (0-11)
	Recurring       map[string]MonthAmounts // categoryID ("" = uncategorized)
	GoalsByCategory map[string]MonthAmounts // categoryID
	GoalsByBudget   map[string]MonthAmounts // budgetID
	// Error reports arithmetic that could not be represented. Partial amounts are
	// retained for inspection but callers must not present them as complete.
	Error error
}

// projectionSteps bounds the recurring-occurrence walk so a degenerate imported
// schedule (or a very stale NextDue that must fast-forward into the year) can
// never loop forever. Daily cadence across a couple of years of backlog stays
// well inside this.
const projectionSteps = 2000

// Project expands recurring bills and goals into the months of `year` at or after fromMonth (0-based), as
// seen on the day today. Amounts are converted to base-currency minor units through rates.
//
// A recurring OUTFLOW (negative amount) contributes its absolute amount to every
// occurrence of its cadence that lands in a projected month, keyed by its
// CategoryID. One without an exchange rate is skipped.
//
// A goal adds what it still has to find itself in a month, see goalplan.Ahead: never what a bill brings that
// is projected already. It is keyed by its CategoryID when set, otherwise by each of its BudgetIDs. One
// whose amounts are not known adds nothing and sets Error, so nobody shows a false zero.
//
// recs and gs are all of the household's, because a goal can wait for another one or for a bill. count says which of
// them are added up.
func Project(recs []domain.Recurring, gs []goalplan.Goal, count Counting, year, fromMonth int, base string, rates currency.Rates, today time.Time) Projection {
	p, projected := projectBills(recs, count, year, max(fromMonth, 0), base, rates)
	if p.FromMonth < 12 {
		p.addGoals(gs, count, projected, base, rates, today)
	}
	return p
}

// Counting says which bills and goals a projection adds up, such as those that a budget of one person counts. Without
// a function it is all of them.
type Counting struct {
	Bill func(domain.Recurring) bool
	Goal func(domain.Goal) bool
}

// spreadBill returns what each month of a year from fromMonth on puts aside for a bill that is spread over months,
// using the bill's price in force during each month.
func spreadBill(r domain.Recurring, year, fromMonth int, base string, rates currency.Rates) (out MonthAmounts, falls bool, err error) {
	for m := fromMonth; m < 12; m++ {
		start := time.Date(year, time.Month(m+1), 1, 0, 0, 0, 0, time.UTC)
		end := start.AddDate(0, 1, 0)
		if !r.SpreadOn(end.AddDate(0, 0, -1)) {
			continue
		}
		absolute, absErr := r.AmountOn(end.AddDate(0, 0, -1)).AbsChecked()
		if absErr != nil {
			return out, false, absErr
		}
		minor, convErr := currency.ConvertBetween(absolute.Amount, absolute.Currency, base, rates)
		if convErr != nil || minor == 0 {
			continue
		}
		began, firstDue := r.SpreadFirstCycle()
		part, setErr := smoothing.FirstCycle(money.New(minor, base), r.Cadence, began, firstDue, start, end)
		if setErr != nil {
			return out, false, setErr
		}
		out[m], falls = part.Amount, true
	}
	return out, falls, nil
}

// projectBills projects the bills that count, and tells which of all of them are paid or saved for in these months.
func projectBills(recs []domain.Recurring, count Counting, year, fromMonth int, base string, rates currency.Rates) (Projection, map[string]bool) {
	p := Projection{
		Year:            year,
		FromMonth:       fromMonth,
		Recurring:       map[string]MonthAmounts{},
		GoalsByCategory: map[string]MonthAmounts{},
		GoalsByBudget:   map[string]MonthAmounts{},
	}
	if fromMonth > 11 {
		return p, nil // whole year is in the past — nothing to project
	}
	projected := make(map[string]bool, len(recs))
	for _, r := range recs {
		if !r.Active() || !r.Amount.IsNegative() || r.NextDue.IsZero() { // only active bills / money-out are projected spend
			continue
		}
		months, falls, err := billMonths(r, year, fromMonth, base, rates)
		projected[r.ID] = falls
		if count.Bill != nil && !count.Bill(r) {
			continue
		}
		if err == nil {
			sum := p.Recurring[r.CategoryID]
			err = mergeMonths(&sum, months)
			p.Recurring[r.CategoryID] = sum
		}
		if err != nil {
			p.Error = fmt.Errorf("recurring %q: %w", r.ID, err)
		}
	}
	return p, projected
}

// billMonths returns what a bill comes to in each month of a year from fromMonth on, and whether it falls in one of
// them. One without an exchange rate falls in none.
func billMonths(r domain.Recurring, year, fromMonth int, base string, rates currency.Rates) (out MonthAmounts, falls bool, err error) {
	if r.Smooths() {
		// Every month puts its part aside, as the page of the month does, also the one in which the bill is paid.
		return spreadBill(r, year, fromMonth, base, rates)
	}
	absolute, err := r.Amount.AbsChecked()
	if err != nil {
		return out, false, err
	}
	minor, err := currency.ConvertBetween(absolute.Amount, r.Amount.Currency, base, rates)
	if err != nil || minor == 0 {
		return out, false, nil
	}
	yearStart := time.Date(year, time.January, 1, 0, 0, 0, 0, time.UTC)
	yearEnd := time.Date(year+1, time.January, 1, 0, 0, 0, 0, time.UTC) // exclusive
	add := func(day time.Time) {
		if m := int(day.Month()) - 1; m >= fromMonth && err == nil {
			falls = true
			out[m], err = money.Add(out[m], minor)
		}
	}
	for _, moved := range r.MovedIn(yearStart, yearEnd.Add(-1)) {
		add(moved.Day)
	}
	d := r.NextDue.UTC()
	for i := 0; i < projectionSteps && d.Before(yearEnd); i++ {
		if !d.Before(yearStart) && !r.MovedAway(d) {
			add(d)
		}
		next := r.DueAfter(d)
		if !next.After(d) { // guard: a cadence that fails to advance would loop
			break
		}
		d = next
	}
	return out, falls, err
}

// addGoals adds what goals ask for. A goal that saves for a bill which is projected already asks for the same
// money, so it adds nothing.
func (p *Projection) addGoals(gs []goalplan.Goal, count Counting, projected map[string]bool, base string, rates currency.Rates, today time.Time) {
	first := dateutil.MonthsBetween(today, time.Date(p.Year, time.January, 1, 0, 0, 0, 0, time.UTC))
	asks, err := goalplan.Ahead(gs, rates, today, max(first+12, 0))
	if err != nil {
		p.Error = fmt.Errorf("what goals ask for: %w", err)
		return
	}
	for _, g := range gs {
		if g.Archived || g.CategoryID != "" && count.Goal != nil && !count.Goal(g.Goal) {
			continue // a goal without a category is for the budgets that it names
		}
		if billID := smoothing.SmoothingRecurringID(g.Goal); billID != "" && projected[billID] {
			continue
		}
		if !g.Known() {
			p.Error = fmt.Errorf("goal %q: %w: %s", g.ID, currency.ErrUnknownRate, strings.Join(g.Missing, ", "))
			continue
		}
		var months MonthAmounts
		for m := max(p.FromMonth, -first); m < 12 && asks[g.ID] != nil; m++ {
			if months[m], err = currency.ConvertBetween(asks[g.ID][first+m], g.TargetAmount.Currency, base, rates); err != nil {
				p.Error = fmt.Errorf("goal %q: %w", g.ID, err)
			}
		}
		if months == (MonthAmounts{}) {
			continue
		}
		if g.CategoryID != "" {
			p.merge(p.GoalsByCategory, g.CategoryID, months, base)
			continue
		}
		for id, share := range splitGoalMonths(months, uniqueIDs(g.BudgetIDs)) {
			p.merge(p.GoalsByBudget, id, share, base)
		}
	}
}

func (p *Projection) merge(to map[string]MonthAmounts, id string, months MonthAmounts, base string) {
	sum := to[id]
	if err := mergeMonths(&sum, months); err != nil {
		p.Error = fmt.Errorf("goals for %q: %w", id, err)
	}
	to[id] = sum
}

func uniqueIDs(ids []string) []string {
	seen := make(map[string]bool, len(ids))
	out := make([]string, 0, len(ids))
	for _, id := range ids {
		if id == "" || seen[id] {
			continue
		}
		seen[id] = true
		out = append(out, id)
	}
	sort.Strings(out)
	return out
}

// splitGoalMonths divides each monthly assignment evenly across linked budgets.
// Integer remainders go to the earliest budget ID, so the shares are stable and
// always add back to the exact goal assignment.
func splitGoalMonths(amounts MonthAmounts, budgetIDs []string) map[string]MonthAmounts {
	out := make(map[string]MonthAmounts, len(budgetIDs))
	if len(budgetIDs) == 0 {
		return out
	}
	count := int64(len(budgetIDs))
	for _, id := range budgetIDs {
		out[id] = MonthAmounts{}
	}
	for month, amount := range amounts {
		share, remainder := amount/count, amount%count
		for i, id := range budgetIDs {
			months := out[id]
			months[month] = share
			if int64(i) < remainder {
				months[month]++
			}
			out[id] = months
		}
	}
	return out
}

// ScaleMonthlyIncome returns a monthly income estimate for a half-open date
// window. Partial calendar months are prorated by their actual day count.
func ScaleMonthlyIncome(monthly money.Money, start, end time.Time) (money.Money, error) {
	if !end.After(start) {
		return money.Zero(monthly.Currency), nil
	}
	total := money.Zero(monthly.Currency)
	for cursor := start.UTC(); cursor.Before(end.UTC()); {
		next := time.Date(cursor.Year(), cursor.Month()+1, 1, 0, 0, 0, 0, time.UTC)
		segmentEnd := next
		if end.UTC().Before(segmentEnd) {
			segmentEnd = end.UTC()
		}
		monthStart := time.Date(cursor.Year(), cursor.Month(), 1, 0, 0, 0, 0, time.UTC)
		monthDays := int64(next.Sub(monthStart).Hours() / 24)
		days := int64(segmentEnd.Sub(cursor).Hours() / 24)
		part, err := monthly.MulDiv(days, monthDays, money.RoundHalfAwayFromZero)
		if err != nil {
			return money.Money{}, fmt.Errorf("scale monthly income: %w", err)
		}
		total, err = total.Add(part)
		if err != nil {
			return money.Money{}, fmt.Errorf("sum window income: %w", err)
		}
		cursor = segmentEnd
	}
	return total, nil
}

// PerBudget folds the projection onto grid rows: for each budget it sums the
// recurring outflow and goal contributions of every category the budget covers
// (covers[budgetID] is the budget's rollup category set, exactly as
// budgeting.BuildAnnualGrid consumes it) plus any goals associated with the
// budget directly. The returned per-budget MonthAmounts are the projected spend
// a caller pre-fills into that budget's future cells.
func (p Projection) PerBudget(budgetIDs []string, covers map[string]map[string]bool) (map[string]MonthAmounts, error) {
	out := make(map[string]MonthAmounts, len(budgetIDs))
	for _, bID := range budgetIDs {
		var row MonthAmounts
		for cat := range covers[bID] {
			if ra, ok := p.Recurring[cat]; ok {
				if err := mergeMonths(&row, ra); err != nil {
					return nil, err
				}
			}
			if ga, ok := p.GoalsByCategory[cat]; ok {
				if err := mergeMonths(&row, ga); err != nil {
					return nil, err
				}
			}
		}
		if gb, ok := p.GoalsByBudget[bID]; ok {
			if err := mergeMonths(&row, gb); err != nil {
				return nil, err
			}
		}
		out[bID] = row
	}
	return out, p.Error
}

// TotalUnique sums category projections once across overlapping budget covers,
// plus budget-linked goals once per budget. It is the correct footer total when
// a category is tracked by more than one budget.
func (p Projection) TotalUnique(budgetIDs []string, covers map[string]map[string]bool) (MonthAmounts, error) {
	var total MonthAmounts
	seen := map[string]bool{}
	for _, id := range budgetIDs {
		for categoryID := range covers[id] {
			if seen[categoryID] {
				continue
			}
			seen[categoryID] = true
			if err := mergeMonths(&total, p.Recurring[categoryID]); err != nil {
				return MonthAmounts{}, err
			}
			if err := mergeMonths(&total, p.GoalsByCategory[categoryID]); err != nil {
				return MonthAmounts{}, err
			}
		}
		if err := mergeMonths(&total, p.GoalsByBudget[id]); err != nil {
			return MonthAmounts{}, err
		}
	}
	return total, p.Error
}

func mergeMonths(dst *MonthAmounts, src MonthAmounts) error {
	for month, amount := range src {
		value, err := money.Add(dst[month], amount)
		if err != nil {
			return err
		}
		dst[month] = value
	}
	return nil
}
