// SPDX-License-Identifier: MIT

package budgets

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/monstercameron/CashFlux/internal/budgeting"
	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/goals"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernelread"
	"github.com/monstercameron/CashFlux/internal/kernelread/goalbook"
	"github.com/monstercameron/CashFlux/internal/money"
)

func (s service) SetMethod(ctx context.Context, method Method) (kernel.Receipt, error) {
	return s.do(ctx, "budgets.setMethod", func(tx *kernel.Tx) error {
		var problems kernel.Problems
		if !budgeting.Methodology(method).Valid() {
			problems.Add("method", ProblemMethod)
			return problems.Err()
		}
		household, err := kernel.Settings(tx)
		if err != nil || household.BudgetMethodology == string(method) {
			return err
		}
		before, err := s.view(tx, tx.Now())
		if err != nil {
			return err
		}
		household.BudgetMethodology = string(method)
		if err := kernel.PutSettings(tx, household); err != nil {
			return err
		}
		if err := s.changeEnvelopes(tx, before, budgeting.Methodology(method)); err != nil {
			return err
		}
		return recordFlexSpan(tx, before.method, budgeting.Methodology(method))
	})
}

// changeEnvelopes starts the budgets that a change of the household's method turns into envelopes with the
// money of their period, so that what was left or overspent long ago does not come back. Those that are none any more keep
// what they had in the periods before, including budgets already removed so past months never shift.
func (s service) changeEnvelopes(tx *kernel.Tx, before calendar, method budgeting.Methodology) error {
	all, err := kernelread.BudgetsWithRemoved(tx)
	if err != nil {
		return err
	}
	now := before
	now.method = method
	month := dateutil.MonthStart(dateutil.DayStart(before.day))
	for _, b := range all {
		if budgeting.Unusable(b) != nil {
			continue
		}
		carried := before.carries(b)
		if carried == now.carries(b) {
			continue
		}
		if !b.EndedOn.IsZero() {
			if !carried || hasStopForMonth(b, dateutil.DayStart(b.EndedOn)) {
				continue
			}
			b = b.WithBaseCurrency(before.base)
			stopDay := now.of(b).day
			if ended := dateutil.DayStart(b.EndedOn); ended.Before(month) {
				stopDay = ended
			}
			b = budgeting.StopCarry(b, b, stopDay, now.weekStart, now.payday)
			if err := kernel.Put(tx, kernel.Budgets, b); err != nil {
				return err
			}
			continue
		}
		b = b.WithBaseCurrency(before.base)
		if b, err = now.changeCarry(b, b, carried); err != nil {
			return err
		}
		if err := kernel.Put(tx, kernel.Budgets, b); err != nil {
			return err
		}
	}
	return nil
}

func (s service) SetFlexAmount(ctx context.Context, change FlexAmount) (kernel.Receipt, error) {
	return s.do(ctx, "budgets.setFlexAmount", func(tx *kernel.Tx) error {
		household, err := kernel.Settings(tx)
		if err != nil {
			return err
		}
		if err := checkAmount(change.Amount, household.BaseCurrency); err != nil {
			return err
		}
		in, err := s.view(tx, change.Day)
		if err != nil {
			return err
		}
		plan, err := kernelread.FlexPlan(tx, household)
		if err != nil {
			return err
		}
		plan = plan.With(in.day, change.Amount, change.ForGood)
		raw, err := plan.Stored()
		if err != nil {
			return err
		}
		if household.FlexBudget != plan.Usual.Amount {
			household.FlexBudget = plan.Usual.Amount
			if err := kernel.PutSettings(tx, household); err != nil {
				return err
			}
		}
		if raw == "" {
			return kernel.ClearValue(tx, kernel.Values, budgeting.FlexPlanKey)
		}
		return kernel.SetValue(tx, kernel.Values, budgeting.FlexPlanKey, raw)
	})
}

// checkAmount accepts zero and more in the given currency, up to money.MaxMinor.
func checkAmount(amount money.Money, currency string) error {
	var problems kernel.Problems
	if amount.Currency != currency {
		problems.Add("amount", ProblemCurrency, currency)
	} else if amount.IsNegative() {
		problems.Add("amount", ProblemAmountOrZero)
	} else if amount.ExceedsMax() {
		problems.Add("amount", ProblemTooLarge)
	}
	return problems.Err()
}

func (s service) Classify(ctx context.Context, classes map[string]Class) (kernel.Receipt, error) {
	return s.do(ctx, "budgets.classify", func(tx *kernel.Tx) error {
		for _, id := range slices.Sorted(maps.Keys(classes)) {
			class := domain.CategoryClass(classes[id])
			if !class.Valid() {
				var problems kernel.Problems
				problems.Add(id, ProblemClass)
				return problems.Err()
			}
			category, err := kernel.Require(tx, kernel.Categories, id)
			if err != nil {
				return err
			}
			if category.CategoryClass == class {
				continue
			}
			category.CategoryClass = class
			if err := kernel.Put(tx, kernel.Categories, category); err != nil {
				return err
			}
		}
		return nil
	})
}

func (s service) SetMonthlySavings(ctx context.Context, accountID string, amount money.Money) (kernel.Receipt, error) {
	return s.do(ctx, "budgets.setMonthlySavings", func(tx *kernel.Tx) error {
		account, err := savingsAccount(tx, accountID)
		if err != nil {
			return err
		}
		if err := checkAmount(amount, account.Currency); err != nil || account.MonthlySavings == amount {
			return err
		}
		account.MonthlySavings = amount
		return kernel.Put(tx, kernel.Accounts, account)
	})
}

// savingsAccount returns an account with its currency, and that of its monthly amount, filled in.
func savingsAccount(tx *kernel.Tx, id string) (domain.Account, error) {
	account, err := kernel.Require(tx, kernel.Accounts, id)
	if err != nil {
		return account, err
	}
	if account.Currency == "" {
		household, err := kernel.Settings(tx)
		if err != nil {
			return account, err
		}
		account.Currency = household.BaseCurrency
	}
	return account, nil
}

func (s service) SpreadSavings(ctx context.Context, spread Spread) (kernel.Receipt, error) {
	return s.do(ctx, "budgets.spreadSavings", func(tx *kernel.Tx) error {
		in, err := s.view(tx, tx.Today())
		if err != nil {
			return err
		}
		if err := checkAmount(spread.Amount, in.base); err != nil {
			return err
		}
		var accounts []domain.Account
		var refused string
		seenIDs := make(map[string]bool, len(spread.Accounts))
		for _, seen := range spread.Accounts {
			if seenIDs[seen.AccountID] {
				return kernel.ErrInvalid
			}
			seenIDs[seen.AccountID] = true
			account, err := savingsAccount(tx, seen.AccountID)
			if err != nil {
				return err
			}
			if account.MonthlySavings.Amount != seen.Amount.Amount {
				return kernel.ErrConflict
			}
			if _, err := in.rates.Convert(money.New(1, in.base), account.Currency); err != nil {
				tx.Notify(NoticeLeftOut, account.Name, account.Currency)
				refused = account.Currency
				continue
			}
			accounts = append(accounts, account)
		}
		if len(accounts) == 0 || !spread.Amount.IsPositive() {
			var problems kernel.Problems
			if refused != "" {
				problems.Add("", ProblemRate, refused)
			} else {
				problems.Add("amount", ProblemNothingLeft)
			}
			return problems.Err()
		}
		return in.spread(tx, spread.Amount, accounts)
	})
}

func (in calendar) spread(tx *kernel.Tx, amount money.Money, accounts []domain.Account) error {
	for len(accounts) > 0 {
		shares, err := money.Allocate(amount.Amount, slices.Repeat([]int64{1}, len(accounts)))
		if err != nil {
			return err
		}
		converted := make([]money.Money, len(accounts))
		var kept, dropped []domain.Account
		for i, account := range accounts {
			share, err := convertFloor(in.rates, money.New(shares[i], amount.Currency), account.Currency)
			if err != nil {
				if errors.Is(err, money.ErrOverflow) {
					return tooLarge()
				}
				return err
			}
			if !share.IsPositive() {
				dropped = append(dropped, account)
				continue
			}
			converted[i] = share
			kept = append(kept, account)
		}
		if len(dropped) == 0 {
			return writeSpread(tx, accounts, converted)
		}
		for _, account := range dropped {
			tx.Notify(NoticeTooSmall, account.Name, account.Currency)
		}
		accounts = kept
	}
	var problems kernel.Problems
	problems.Add("amount", ProblemTooSmall)
	return problems.Err()
}

func writeSpread(tx *kernel.Tx, accounts []domain.Account, shares []money.Money) error {
	for i, account := range accounts {
		share := shares[i]
		total, err := money.Add(account.MonthlySavings.Amount, share.Amount)
		if err != nil {
			return tooLarge()
		}
		next := money.New(total, account.Currency)
		if share.ExceedsMax() || next.ExceedsMax() {
			return tooLarge()
		}
		account.MonthlySavings = next
		if err := kernel.Put(tx, kernel.Accounts, account); err != nil {
			return err
		}
	}
	return nil
}

// convertFloor converts amount (in rates.Base) to toCurrency, rounding toward zero so
// the converted share is never worth more than the base share requested.
func convertFloor(rates currency.Rates, amount money.Money, toCurrency string) (money.Money, error) {
	to := strings.ToUpper(strings.TrimSpace(toCurrency))
	from := strings.ToUpper(strings.TrimSpace(amount.Currency))
	if from == to {
		return money.New(amount.Amount, to), nil
	}
	toRate, ok := rates.Rates[to]
	if !ok {
		return money.Money{}, fmt.Errorf("%w: %s", currency.ErrUnknownRate, to)
	}
	if toRate.Sign() <= 0 {
		return money.Money{}, fmt.Errorf("%w: %s", currency.ErrInvalidRate, to)
	}
	one, err := money.NewRate(1, 1)
	if err != nil {
		return money.Money{}, err
	}
	rate, err := one.Div(toRate)
	if err != nil {
		return money.Money{}, err
	}
	toWhole, fromWhole := rates.TwoDecimals.Whole(to), rates.TwoDecimals.Whole(from)
	if toWhole != fromWhole {
		units, err := money.NewRate(toWhole, fromWhole)
		if err != nil {
			return money.Money{}, err
		}
		rate = rate.Mul(units)
	}
	converted, err := rate.Of(amount.Amount, money.RoundTowardZero)
	if err != nil {
		return money.Money{}, err
	}
	return money.New(converted, to), nil
}

func (s service) MatchGoal(ctx context.Context, goalID string, amount money.Money) (kernel.Receipt, error) {
	return s.do(ctx, "budgets.matchGoal", func(tx *kernel.Tx) error {
		goal, err := goalbook.Require(tx, goalID, tx.Today())
		if err != nil {
			return err
		}
		if !goals.AcceptsMoney(goal) {
			var problems kernel.Problems
			problems.Add("goal", ProblemGoal)
			return problems.Err()
		}
		if err := checkAmount(amount, goal.TargetAmount.Currency); err != nil {
			return err
		}
		goal.MonthlyContribution = amount
		return goalbook.Put(tx, goal)
	})
}
