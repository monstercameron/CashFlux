// SPDX-License-Identifier: MIT

package goals

import (
	"context"
	"maps"
	"strings"
	"time"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/customfields"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/goalplan"
	"github.com/monstercameron/CashFlux/internal/goals"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernelread"
	"github.com/monstercameron/CashFlux/internal/money"
)

const (
	mostChecks = 1000
	// mostGrowth is 30% a year in hundredths of a percent.
	mostGrowth = 3000
)

var kinds = map[Measure]domain.GoalKind{Money: domain.GoalKindFinancial, Steps: domain.GoalKindChecklist,
	Once: domain.GoalKindMilestone, Checks: domain.GoalKindHabit}

func (s service) Add(ctx context.Context, draft Draft) (kernel.Receipt, error) {
	return s.do(ctx, "goals.add", func(tx *kernel.Tx) error {
		_, again, err := kernel.Get(tx, kernel.Goals, draft.ID)
		if err != nil {
			return err
		}
		goal, err := apply(tx, domain.Goal{ID: draft.ID}, draft, true)
		if err != nil {
			return err
		}
		if draft.Idea == IdeaEmergency {
			goal.Idea = string(IdeaEmergency)
		}
		if goal.IsSinkingFund && goal.CategoryID != "" {
			txns, err := kernel.List(tx, kernel.Transactions)
			if err != nil {
				return err
			}
			goal = goals.PendingFuture(goal, txns, tx.Today())
		}
		goal.CreatedAt, goal.LastReviewedAt = tx.Now(), tx.Now()
		// The order it gets may differ when the same request comes again, and that is no conflict.
		if err := kernel.Create(tx, kernel.Goals, goal, func(g *domain.Goal) {
			g.CreatedAt, g.LastReviewedAt, g.FundingOrder, g.DebtStart = time.Time{}, time.Time{}, 0, nil
		}); err != nil || again {
			return err
		}
		return comesLast(tx, goal.ID)
	})
}

func (s service) Edit(ctx context.Context, edit Edit) (kernel.Receipt, error) {
	return s.do(ctx, "goals.edit", func(tx *kernel.Tx) error {
		before, err := kernel.RequireStamp(tx, kernel.Goals, edit.ID, edit.Stamp)
		if err != nil {
			return err
		}
		if err := notOfABill(before); err != nil {
			return err
		}
		goal, err := apply(tx, before, edit.Draft, false)
		if err != nil {
			return err
		}
		if goal.IsSinkingFund && goal.CategoryID != "" && (!before.IsSinkingFund || before.CategoryID != goal.CategoryID) {
			txns, err := kernel.List(tx, kernel.Transactions)
			if err != nil {
				return err
			}
			goal = goals.PendingFuture(goal, txns, tx.Today())
		}
		return kernel.Put(tx, kernel.Goals, goal)
	})
}

// apply puts what a form shows into a goal. Everything else of the goal stays.
func apply(tx *kernel.Tx, goal domain.Goal, d Draft, added bool) (domain.Goal, error) {
	household, err := kernel.Settings(tx)
	if err != nil {
		return goal, err
	}
	before := goal
	var problems kernel.Problems
	if goal.Name = strings.TrimSpace(d.Name); goal.Name == "" {
		problems.Add("name", ProblemName)
	}
	goal.Notes = strings.TrimSpace(d.Note)

	kind, known := kinds[d.Measure]
	switch {
	case !known, !added && kind != before.EffectiveKind() && holdsMoney(before):
		problems.Add("measure", ProblemMeasure)
	case added || kind != before.EffectiveKind(): // older goals have no kind, and saving them as they are changes nothing
		goal.Kind = kind
	}
	currencyOf(&problems, before, d, added, kernelread.Rates(household))
	switch d.Measure {
	case Money:
		amounts(&problems, &goal, d)
	case Checks:
		goal = withoutMoney(goal, household.BaseCurrency)
		checks(&problems, &goal, d)
	default:
		goal = withoutMoney(goal, household.BaseCurrency)
	}

	goal.TargetDate = time.Time{}
	if !d.Day.IsZero() {
		goal.TargetDate = dateutil.CalendarDayUTC(d.Day)
		if goal.TargetDate.Before(tx.Today()) && (added || !goal.TargetDate.Equal(before.TargetDate)) {
			problems.Add("day", ProblemPast)
		}
	}
	if err := links(tx, &problems, &goal, before, d); err != nil {
		return goal, err
	}
	if err := custom(tx, &problems, &goal, before, d); err != nil {
		return goal, err
	}
	return goal, problems.Err()
}

// currencyOf checks the currency of a form. It never changes, and one that lost its rate can stay.
func currencyOf(problems *kernel.Problems, before domain.Goal, d Draft, added bool, rates currency.Rates) {
	if d.Measure != Money {
		return
	}
	if !added && before.IsFinancial() {
		if d.Currency != goalCurrency(before) {
			problems.Add("currency", ProblemCurrency)
		}
		return
	}
	if _, err := rates.Convert(money.New(1, d.Currency), rates.Base); d.Currency == "" || err != nil {
		problems.Add("currency", ProblemCurrency)
	}
}

func amounts(problems *kernel.Problems, goal *domain.Goal, d Draft) {
	if d.Target == nil || !d.Target.IsPositive() || d.Target.Currency != d.Currency {
		problems.Add("target", ProblemTarget)
	} else if d.Target.ExceedsMax() {
		problems.Add("target", ProblemTooLarge)
	} else {
		goal.TargetAmount = *d.Target
	}
	if goal.CurrentAmount.Currency == "" {
		goal.CurrentAmount.Currency = d.Currency
	}
	goal.MonthlyContribution = money.Money{}
	if d.Monthly != nil {
		if !d.Monthly.IsPositive() || d.Monthly.Currency != d.Currency {
			problems.Add("monthly", ProblemMonthly)
		} else if d.Monthly.ExceedsMax() {
			problems.Add("monthly", ProblemTooLarge)
		}
		goal.MonthlyContribution = *d.Monthly
	}
	goal.ExpectedReturnBips = 0
	if d.Growth != nil {
		if *d.Growth < 0 || *d.Growth > mostGrowth {
			problems.Add("growth", ProblemGrowth)
		}
		goal.ExpectedReturnBips = *d.Growth
	}
	goal.HabitTarget, goal.HabitCadence = 0, ""
}

func checks(problems *kernel.Problems, goal *domain.Goal, d Draft) {
	if d.Count == nil || *d.Count < 1 || *d.Count > mostChecks {
		problems.Add("count", ProblemCount)
	} else {
		goal.HabitTarget = *d.Count
	}
	switch d.Rhythm {
	case Weekly, EveryTwoWeeks, Monthly, Quarterly, Yearly:
		goal.HabitCadence = domain.RecurringCadence(d.Rhythm)
	default:
		if goal.HabitCadence == "" || string(goal.HabitCadence) != string(d.Rhythm) { // older versions had more
			problems.Add("rhythm", ProblemRhythm)
		}
	}
}

// withoutMoney clears what only a goal about money has. The store wants a currency all the same.
func withoutMoney(goal domain.Goal, base string) domain.Goal {
	if goal.TargetAmount.Currency != "" {
		base = goal.TargetAmount.Currency
	}
	goal.TargetAmount, goal.CurrentAmount = money.Zero(base), money.Zero(base)
	goal.MonthlyContribution, goal.ExpectedReturnBips = money.Money{}, 0
	goal.HabitTarget, goal.HabitCadence = 0, ""
	return goal
}

func holdsMoney(goal domain.Goal) bool {
	return !goal.CurrentAmount.IsZero() || len(goal.Allocations) > 0
}

// links checks the records a form names. One that was named before may have changed since; keeping
// it is no mistake of the person who edits something else.
func links(tx *kernel.Tx, problems *kernel.Problems, goal *domain.Goal, before domain.Goal, d Draft) error {
	goal.AccountID = d.AccountID
	if d.AccountID != "" && d.AccountID != before.AccountID {
		account, err := kernel.Require(tx, kernel.Accounts, d.AccountID)
		if err != nil {
			return err
		}
		switch {
		case account.IsLiability() && goal.IsFinancial():
			if err := collect(problems, "account", untaken(tx, account, goal.ID)); err != nil {
				return err
			}
			if holdsAside(before) {
				problems.Add("account", ProblemFreeFirst, goal.Name)
			}
			if goal.DebtStart, err = debtStart(tx, tx, account); err != nil {
				return err
			}
		case !goalplan.Holds(account):
			problems.Add("account", ProblemAccount, account.Name)
		}
	}
	var err error
	if *goal, err = leaves(tx, *goal, before); err != nil {
		return err
	}
	goal.OwnerID, goal.Scope = d.OwnerID, domain.ScopeIndividual
	if d.OwnerID == "" || d.OwnerID == Shared {
		goal.OwnerID, goal.Scope = domain.GroupOwnerID, domain.ScopeShared
	} else if d.OwnerID != before.OwnerID {
		if _, exists, err := kernel.Get(tx, kernel.Members, d.OwnerID); err != nil {
			return err
		} else if !exists {
			problems.Add("owner", ProblemOwner)
		}
	}
	if d.CategoryID == categoryOf(before) {
		return nil
	}
	goal.CategoryID, goal.IsSinkingFund = d.CategoryID, d.CategoryID != ""
	if d.CategoryID == "" {
		return nil
	}
	category, exists, err := kernel.Get(tx, kernel.Categories, d.CategoryID)
	if err == nil && (!exists || category.Kind != domain.KindExpense) {
		problems.Add("category", ProblemCategory)
	}
	return err
}

// categoryOf returns the category whose purchases are paid with the money of a goal. Older versions
// could name one without that.
func categoryOf(goal domain.Goal) string {
	if !goal.IsSinkingFund {
		return ""
	}
	return goal.CategoryID
}

func fieldsOf(r kernel.Reader) ([]customfields.Def, error) {
	all, err := kernel.List(r, kernel.CustomFields)
	return customfields.Of(all, "goal"), err
}

// custom takes over the household's own fields. What else is kept there belongs to the app.
func custom(tx *kernel.Tx, problems *kernel.Problems, goal *domain.Goal, before domain.Goal, d Draft) error {
	fields, err := fieldsOf(tx)
	if err != nil {
		return err
	}
	values := maps.Clone(before.Custom)
	for _, field := range fields {
		delete(values, field.Key)
		value, there := d.Custom[field.Key]
		if there && value != nil && value != "" {
			if values == nil {
				values = map[string]any{}
			}
			values[field.Key] = value
		}
		if issues := customfields.Validate([]customfields.Def{field}, values); len(issues) > 0 {
			problems.Add("custom."+field.Key, ProblemCustom, field.Label)
		}
	}
	if len(values) == 0 {
		values = nil
	}
	goal.Custom = values
	return nil
}

func formOf(goal domain.Goal, stamp kernel.Stamp) Form {
	d := Draft{ID: goal.ID, Name: goal.Name, Measure: measureOf(goal), Currency: goalCurrency(goal), AccountID: goal.AccountID,
		OwnerID: goal.OwnerID, CategoryID: categoryOf(goal), Note: goal.Notes, Custom: maps.Clone(goal.Custom)}
	if shared(goal) {
		d.OwnerID = Shared
	}
	if !goal.TargetDate.IsZero() {
		d.Day = dateutil.CalendarDayUTC(goal.TargetDate)
	}
	switch d.Measure {
	case Money:
		d.Target = ptr(goal.TargetAmount)
		if goal.MonthlyContribution.IsPositive() {
			d.Monthly = ptr(goal.MonthlyContribution)
		}
		if goal.ExpectedReturnBips > 0 {
			d.Growth = ptr(goal.ExpectedReturnBips)
		}
	case Checks:
		d.Count, d.Rhythm = ptr(goal.HabitTarget), Rhythm(goal.HabitCadence)
	}
	if goal.Idea == string(IdeaEmergency) {
		d.Idea = IdeaEmergency
	}
	return Form{Draft: d, Stamp: stamp}
}

func notOfABill(goal domain.Goal) error {
	if billOf(goal) != "" {
		return problem("goal", ProblemBill, goal.Name)
	}
	return nil
}
