// SPDX-License-Identifier: MIT

package recurring

import (
	"context"

	"github.com/monstercameron/CashFlux/internal/budgeting"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernelread"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/pricecreep"
)

func (s service) AcceptPrice(ctx context.Context, change PriceChange) (kernel.Receipt, error) {
	return s.do(ctx, "acceptPrice", func(tx *kernel.Tx) error {
		item, err := priced(tx, change.ID, change.Price)
		if err != nil {
			return err
		}
		if change.BudgetID != "" {
			if err := raise(tx, item, change); err != nil {
				return err
			}
		}
		price := change.Price
		if item.Amount.IsNegative() {
			if price, err = price.NegChecked(); err != nil {
				return problem("price", ProblemAmount)
			}
		}
		item.Amount = price
		return kernel.Put(tx, kernel.Recurring, item)
	})
}

// priced returns the item a price is about after checking the price.
func priced(tx *kernel.Tx, id string, price money.Money) (domain.Recurring, error) {
	item, err := kernel.Require(tx, kernel.Recurring, id)
	switch {
	case err != nil:
		return item, err
	case price.Currency != item.Amount.Currency:
		return item, problem("price", ProblemItemCurrency, item.Amount.Currency)
	case !price.IsPositive():
		return item, problem("price", ProblemAmount)
	}
	return item, nil
}

// raise gives the budget the item counts towards the difference to the new price, from the current
// period on.
func raise(tx *kernel.Tx, item domain.Recurring, change PriceChange) error {
	accounts, err := kernel.List(tx, kernel.Accounts)
	if err != nil {
		return err
	}
	categories, err := kernel.List(tx, kernel.Categories)
	if err != nil {
		return err
	}
	budgets, err := kernel.List(tx, kernel.Budgets)
	if err != nil {
		return err
	}
	budget, ok := pricecreep.BudgetFor(item, accounts, categories, budgets)
	if !ok || budget.ID != change.BudgetID {
		return kernel.ErrConflict
	}
	household, err := kernel.Settings(tx)
	if err != nil {
		return err
	}
	preferences, err := kernelread.Preferences(tx)
	if err != nil {
		return err
	}
	budget = budget.WithBaseCurrency(household.BaseCurrency)
	old, err := item.Amount.AbsChecked()
	if err != nil {
		return problem("price", ProblemAmount)
	}
	more, err := pricecreep.Raise(old, change.Price, item.Cadence, budget, kernelread.Rates(household))
	if err != nil {
		return problem("budget", ProblemBudget)
	}
	weekStart, payday := preferences.WeekStartWeekday(), preferences.PayAnchor()
	start, _ := budgeting.PeriodRangeAnchored(budget.Period, tx.Today(), weekStart, payday)
	current, err := budgeting.BudgetBaseAt(budget, start)
	if err != nil {
		return problem("budget", ProblemBudget)
	}
	if more, err = current.Add(more); err != nil || more.IsNegative() {
		return problem("budget", ProblemBudget)
	}
	if budget, err = budgeting.LimitFrom(budget, more.Amount, tx.Today(), weekStart, payday); err != nil {
		return problem("budget", ProblemBudget)
	}
	return kernel.Put(tx, kernel.Budgets, budget)
}

func (s service) QuestionPrice(ctx context.Context, question PriceQuestion) (kernel.Receipt, error) {
	return s.do(ctx, "questionPrice", func(tx *kernel.Tx) error {
		item, err := priced(tx, question.ID, question.OldPrice)
		if err != nil {
			return err
		}
		return kernel.Create(tx, kernel.Tasks, pricecreep.Task(question.TaskID, item, question.OldPrice))
	})
}
