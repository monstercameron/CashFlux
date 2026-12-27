// SPDX-License-Identifier: MIT

package recurring

import (
	"context"
	"time"

	"github.com/monstercameron/CashFlux/internal/budgeting"
	"github.com/monstercameron/CashFlux/internal/currency"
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
				return err
			}
		}
		// The amount is what tells which debt a bill without a link pays.
		if _, err := rememberDebt(tx, &item, item, item.AccountID); err != nil {
			return err
		}
		before := item
		first, err := stillOpen(tx, item)
		if err != nil {
			return err
		}
		item = nextOn(item, first)
		item.Amount = price
		if err := keepPaid(tx, before, item); err != nil {
			return err
		}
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
	weekStart, payday := preferences.WeekStartWeekday(), preferences.PayAnchor()
	start := budgeting.AmountStart(budget.Period, tx.Today(), weekStart, payday)
	_, after, err := raised(budget, item, change.Price, start, kernelread.Rates(household))
	if err != nil {
		return problem("budget", ProblemBudget)
	}
	if budget, err = budgeting.NewAmount(budget, after.Amount, tx.Today(), tx.Today(), weekStart, payday); err != nil {
		return problem("budget", ProblemBudget)
	}
	return kernel.Put(tx, kernel.Budgets, budget)
}

// raised returns what a budget allows in the period that starts on a day, and what it needs when an
// item costs price instead.
func raised(budget domain.Budget, item domain.Recurring, price money.Money, start time.Time, rates currency.Rates) (now, after money.Money, err error) {
	old, err := item.Amount.AbsChecked()
	if err != nil {
		return now, after, err
	}
	more, err := pricecreep.Raise(old, price, item.Cadence, budget, rates)
	if err != nil {
		return now, after, err
	}
	if now, err = budgeting.BudgetBaseAt(budget, start); err != nil {
		return now, after, err
	}
	if after, err = now.Add(more); err == nil && after.IsNegative() {
		err = kernel.ErrInvalid
	}
	return now, after, err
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
