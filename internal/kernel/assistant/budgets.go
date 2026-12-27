// SPDX-License-Identifier: MIT

package assistant

import (
	"cmp"
	"errors"
	"slices"
	"time"

	"github.com/monstercameron/CashFlux/internal/budgeting"
	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernelread"
	"github.com/monstercameron/CashFlux/internal/lookback"
)

// measured are the budgets as they stood at the end of a day, with all that was gone as spent.
type measured struct {
	day      time.Time
	statuses []budgeting.Status // the worst first
	noRate   map[string]string  // the budgets that cannot be worked out, with the currency that has no rate
	flex     bool               // the everyday amount is the only budget
}

// budgetsNow measures the budgets today.
func (b *books) budgetsNow() (measured, error) {
	if b.budgeted != nil {
		return *b.budgeted, nil
	}
	now, err := b.budgetsAt(b.Today, b.now)
	if err == nil {
		b.budgeted = &now
	}
	return now, err
}

// budgetsAt measures every budget at a moment of a day, over the period of its own that has the day.
func (b *books) budgetsAt(day, moment time.Time) (measured, error) {
	out := measured{day: day, noRate: map[string]string{}}
	input, err := kernelread.Budgets(b.r, moment)
	if err != nil {
		return out, err
	}
	input.Accounts = b.Accounts
	monthEnd := dateutil.AddMonths(dateutil.MonthStart(day), 1)
	everyday := input
	if day.Before(b.Today) && monthEnd.Equal(day.AddDate(0, 0, 1)) {
		everyday.Period.Now = monthEnd // The month was over with that day.
	}
	if view, ok := everyday.EverydayBudget(); ok && view.Valid {
		out.statuses = append(out.statuses, view.Status)
	} else if ok && len(view.NoRate) > 0 {
		out.noRate[budgeting.EverydayID] = view.NoRate[0]
	}
	out.flex = input.HouseholdMethod == budgeting.MethodFlex
	for _, budget := range budgeting.OneByOne(b.budgets, input.HouseholdMethod) {
		own := input
		var begun bool
		if own.Period, begun = input.Period.For(budget, monthEnd); !begun {
			continue
		}
		_, end := budgeting.PeriodRangeAnchored(budget.Period, own.Period.Anchor, own.Period.WeekStart, own.Period.PayCycleAnchor)
		if day.Before(b.Today) && !end.After(day.AddDate(0, 0, 1)) {
			own.Period.Now = end // It was over with that day: nothing was still to come, and what it put aside is gone.
		}
		view := budgeting.EvaluateViewBudget(budget, own)
		if _, active := budgeting.ActiveRange(budget, view.Start, view.End); !active {
			continue // It had not begun, so that it has no limit for these days.
		}
		if view.Error != nil {
			code := b.unrated(view)
			if code == "" {
				return out, view.Error
			}
			out.noRate[budget.ID] = code
			continue
		}
		status := view.Status.Stands()
		status.Budget.Name = b.budgetName(budget)
		out.statuses = append(out.statuses, status)
	}
	budgeting.SortViewStatuses(out.statuses, nil)
	return out, nil
}

// unrated returns the currency without an exchange rate that is in the way of a budget: its own, or that
// of a payment it counts. It is empty when something else is wrong.
func (b *books) unrated(view budgeting.ViewBudget) string {
	if !errors.Is(view.Error, currency.ErrUnknownRate) && !errors.Is(view.Error, currency.ErrInvalidRate) {
		return ""
	}
	if own := view.Budget.Limit.Currency; !b.Rates.Has(own) {
		return own
	}
	covers := func(id string) bool { return view.Budget.TracksCategory(id) || view.Covers[id] }
	for _, payment := range b.Transactions {
		counts := covers(payment.CategoryID) || slices.ContainsFunc(payment.Splits, func(s domain.CategorySplit) bool { return covers(s.CategoryID) })
		if counts && !b.Rates.Has(payment.Amount.Currency) {
			return payment.Amount.Currency
		}
	}
	return view.Budget.Limit.Currency
}

func (b *books) budgetName(budget domain.Budget) string {
	return cmp.Or(budget.Name, b.names[budget.CategoryID])
}

// spendingLimits are the budgets that say how much may be spent, as they stand today. One for saving or
// only for keeping track has nothing that is left of it.
func (b *books) spendingLimits() ([]budgeting.Status, error) {
	now, err := b.budgetsNow()
	return slices.DeleteFunc(slices.Clone(now.statuses), func(s budgeting.Status) bool { return s.Budget.IsSaving() || s.Budget.TrackingOnly }), err
}

// sayBudgets says how the budgets stand, or how they stood at the end of the month in the question. The
// figures of one month are never the answer to a question about another (#179).
func (b *books) sayBudgets(q asks) (answer, error) {
	now, err := b.budgetsNow()
	if err != nil {
		return answer{}, err
	}
	if none := len(now.statuses)+len(now.noRate) == 0; len(b.budgets) == 0 && !now.flex || now.flex && none && !q.timed {
		return answer{says: []Fact{{Kind: SayNoBudgets}}}, nil
	}
	wanted := func(domain.Budget) bool { return true }
	if len(q.words) > 0 {
		budget, ok := one(b.budgets, q.words, b.budgetName)
		if !ok {
			return cannot(Totals), nil
		}
		wanted = func(other domain.Budget) bool { return other.ID == budget.ID }
	}
	if !q.timed || q.days == lookback.Month(b.Today) {
		return b.sayBudgetOf(now, wanted)
	}
	if q.days != lookback.Month(q.days.From) {
		return cannot(Totals), nil
	}
	if q.days.From.After(b.Today) || len(b.spent.Entries(q.days, lookback.Out))+len(b.spent.Entries(q.days, lookback.In)) == 0 {
		return answer{says: []Fact{{Kind: SayNoFigures, Day: q.days.From}}}, nil
	}
	// At noon the last day is inside of every period that has it, also of one that begins with it.
	then, err := b.budgetsAt(q.days.To, q.days.To.Add(12*time.Hour))
	if err != nil {
		return answer{}, err
	}
	return b.sayBudgetOf(then, wanted)
}

// sayBudgetOf says how the budgets that are wanted stand, the worst first.
func (b *books) sayBudgetOf(at measured, wanted func(domain.Budget) bool) (answer, error) {
	var out answer
	for _, status := range at.statuses {
		if !wanted(status.Budget) || len(out.figures) == longestList {
			continue
		}
		if err := out.budget(status, at.day, at.day.Before(b.Today)); err != nil {
			return answer{}, err
		}
	}
	if code, unknown := at.noRate[budgeting.EverydayID]; unknown && wanted(domain.Budget{ID: budgeting.EverydayID}) {
		out.says = append(out.says, Fact{Kind: SayUnknown, Other: budgeting.EverydayID, Currencies: []string{code}})
	}
	for _, budget := range b.budgets {
		if code, unknown := at.noRate[budget.ID]; unknown && wanted(budget) && len(out.says) < longestList {
			out.says = append(out.says, Fact{Kind: SayUnknown, Name: b.budgetName(budget), Currencies: []string{code}})
		}
	}
	switch {
	case len(out.says) > 0:
		return out, nil
	case at.day.Before(b.Today):
		return answer{says: []Fact{{Kind: SayNoFigures, Day: dateutil.MonthStart(at.day)}}}, nil
	}
	return cannot(Totals), nil
}

// wasOf are the words for a budget that is measured at the end of an earlier day.
var wasOf = map[FactKind]FactKind{SayBudget: SayBudgetWas, SayBudgetOver: SayBudgetWasOver, SayBudgetShort: SayBudgetWasShort, SayBudgetMet: SayBudgetWasMet}

// budget says how one budget stood at the end of a day, which is an earlier one or today.
func (a *answer) budget(status budgeting.Status, day time.Time, earlier bool) error {
	fact, total, err := budgetFact(status)
	if err != nil {
		return err
	}
	kind, owner, id := FigureBudget, OfBudgets, status.Budget.ID
	days := lookback.Period{From: dateutil.CalendarDayUTC(status.Start), To: fact.Until}
	switch {
	case status.Budget.TrackingOnly:
		kind, total, days.To = FigureSpent, kernel.Total{Amount: status.Spent}, day
		fact = Fact{Kind: SaySpent, Name: fact.Name, Amount: status.Spent, Day: days.From, Until: day}
	case status.Budget.IsSaving():
		kind, total = FigureGoal, kernel.Total{Amount: status.Spent}
		fact.Kind = SayBudgetShort
		if fact.Amount.Amount <= 0 {
			fact = Fact{Kind: SayBudgetMet, Name: fact.Name, Amount: status.Spent}
		}
	}
	if was, ok := wasOf[fact.Kind]; ok && earlier {
		fact.Kind, fact.Day, fact.Until = was, day, time.Time{}
	}
	a.says = append(a.says, fact)
	a.figure(kind, fact.Name, total, owner, id, days)
	a.figures[len(a.figures)-1].Says.Other = fact.Other
	return nil
}

// budgetFact says what is left of a budget, or by how much it is over.
func budgetFact(status budgeting.Status) (Fact, kernel.Total, error) {
	left, err := status.Limit.Sub(status.Spent)
	if err != nil {
		return Fact{}, kernel.Total{}, err
	}
	fact := Fact{Kind: SayBudget, Name: status.Budget.Name, Amount: left, Until: dateutil.CalendarDayUTC(status.End.AddDate(0, 0, -1))}
	if status.Budget.ID == budgeting.EverydayID {
		fact.Other = budgeting.EverydayID
	}
	if left.IsNegative() && !status.Budget.IsSaving() {
		fact.Kind = SayBudgetOver
		fact.Amount, err = left.NegChecked()
	}
	return fact, kernel.Total{Amount: left}, err
}
