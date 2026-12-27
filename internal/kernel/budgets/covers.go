// SPDX-License-Identifier: MIT

package budgets

import (
	"context"
	"errors"
	"maps"
	"slices"

	"github.com/monstercameron/CashFlux/internal/budgeting"
	"github.com/monstercameron/CashFlux/internal/coverformula"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/engineenv"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernelread"
	"github.com/monstercameron/CashFlux/internal/money"
)

func (s service) Cover(ctx context.Context, cover Cover) (kernel.Receipt, error) {
	return s.do(ctx, "budgets.cover", func(tx *kernel.Tx) error {
		in, err := s.view(tx, cover.Day)
		if err != nil {
			return err
		}
		figures, err := in.figures(tx)
		if err != nil {
			return err
		}
		stored, err := kernel.ByID(tx, kernel.Budgets)
		if err != nil {
			return err
		}
		planned := maps.Clone(stored)
		touched := make(map[string]bool)
		for _, move := range cover.Moves {
			if _, err := kernel.RequireStamp(tx, kernel.Budgets, move.ToID, move.Stamp); err != nil {
				return err
			}
			if err := applyMove(planned, touched, move, cover.ForGood, figures); err != nil {
				return err
			}
		}
		for _, id := range slices.Sorted(maps.Keys(touched)) {
			b, before := planned[id], stored[id].WithBaseCurrency(in.base)
			if cover.ForGood {
				own := in.of(before)
				start, end := own.rangeOf(before.Period)
				base, err := budgeting.BaseInPeriod(before, start, end)
				if err != nil {
					return err
				}
				covered := b.CoveredAt
				if b.Limit != base {
					if b, err = budgeting.LimitFrom(before, b.Limit.Amount, own.day, in.weekStart, in.payday); err != nil {
						return err
					}
				} else {
					b = before
				}
				b.CoveredAt = covered
			}
			if err := kernel.Put(tx, kernel.Budgets, b); err != nil {
				return err
			}
		}
		return nil
	})
}

// applyMove changes the budgets a move touches in planned. Each move sees the ones before it, so
// two cannot spend the same money.
func applyMove(planned map[string]domain.Budget, touched map[string]bool, move Move, forGood bool, in budgeting.ViewInput) error {
	to := planned[move.ToID].WithBaseCurrency(in.Base)
	if err := checkMove(planned, to, move, forGood, in); err != nil {
		return err
	}
	list := slices.Collect(maps.Values(planned))
	request := budgeting.CoverRequest{DestinationID: move.ToID, Shares: move.From, BorrowNext: move.FromNext, Permanent: forGood}
	writes, err := budgeting.PlanCover(list, []budgeting.CoverRequest{request}, in)
	if err != nil {
		return coverProblem(err, to.Name)
	}
	for _, b := range writes {
		planned[b.ID] = b
		touched[b.ID] = true
	}
	return nil
}

func checkMove(planned map[string]domain.Budget, to domain.Budget, move Move, forGood bool, in budgeting.ViewInput) error {
	var problems kernel.Problems
	if to.IsSaving() || to.TrackingOnly || (len(move.From) == 0) == move.FromNext.IsZero() {
		problems.Add("", ProblemSource)
	}
	if !move.FromNext.IsZero() {
		switch {
		case in.Carries(to) || in.PoolRollover || forGood:
			problems.Add("", ProblemFromNext, to.Name)
		case move.FromNext.Currency != to.Limit.Currency:
			problems.Add("", ProblemCurrency, to.Limit.Currency)
		case !move.FromNext.IsPositive():
			problems.Add("", ProblemAmount)
		}
	}
	for _, id := range slices.Sorted(maps.Keys(move.From)) {
		amount := move.From[id]
		from, exists := planned[id]
		from = from.WithBaseCurrency(in.Base)
		switch {
		case !exists || id == move.ToID || from.IsSaving() || from.TrackingOnly:
			problems.Add("", ProblemSource)
			continue
		case amount.Currency != to.Limit.Currency || from.Limit.Currency != to.Limit.Currency:
			problems.Add("", ProblemCurrency, to.Limit.Currency)
			continue
		case !amount.IsPositive():
			problems.Add("", ProblemAmount)
			continue
		}
		funds, err := budgeting.CoverSourceFunds(from, in)
		if err != nil {
			problems.Add("", ProblemUnavailable, from.Name)
			continue
		}
		free := funds.Free
		if forGood {
			fromStart, fromEnd := budgeting.PeriodRangeAnchored(from.Period, in.Period.Own(from).Anchor, in.Period.WeekStart, in.Period.PayCycleAnchor)
			if base, err := budgeting.BaseInPeriod(from, fromStart, fromEnd); err == nil && base.Amount-1 < free.Amount {
				free = money.New(max(base.Amount-1, 0), free.Currency)
			}
		}
		if amount.Amount > free.Amount {
			problems.Add("", ProblemSourceShort, from.Name, free)
		}
	}
	return problems.Err()
}

func coverProblem(err error, name string) error {
	var problems kernel.Problems
	var evaluation *budgeting.BudgetEvaluationError
	switch {
	case errors.Is(err, budgeting.ErrInsufficientSource):
		problems.Add("", ProblemNextShort, name)
	case errors.As(err, &evaluation):
		problems.Add("", ProblemUnavailable, name)
	default:
		return err
	}
	return problems.Err()
}

// formulas gives cover formulas the household's figures for the month of the day.
func (c calendar) formulas(r kernel.Reader) (coverformula.Context, error) {
	figures, err := c.figures(r)
	if err != nil {
		return coverformula.Context{}, err
	}
	data := engineenv.Data{
		Ledger: *figures.Ledger, Transactions: figures.Transactions, Recurring: figures.Recurring, Categories: figures.Categories,
		Rates: c.rates, Now: c.now, WeekStart: c.weekStart, PayCycleAnchor: c.payday, PoolRollover: c.pooled, HouseholdMethod: c.method,
	}
	data.PeriodStart, data.PeriodEnd = dateutil.MonthRange(c.day)
	for _, load := range []func() error{
		func() (err error) { data.Accounts, err = kernel.List(r, kernel.Accounts); return },
		func() (err error) { data.Members, err = kernel.List(r, kernel.Members); return },
		func() (err error) { data.Budgets, err = kernel.List(r, kernel.Budgets); return },
		func() (err error) { data.Goals, err = kernel.List(r, kernel.Goals); return },
		func() (err error) { data.Earmarks, err = kernel.List(r, kernel.Earmarks); return },
		func() (err error) { data.Tasks, err = kernel.List(r, kernel.Tasks); return },
		func() (err error) { data.CustomDefs, err = kernel.List(r, kernel.CustomFields); return },
		func() (err error) { data.Molecules, err = kernel.List(r, kernel.Molecules); return },
		func() error {
			payable, err := kernelread.Payable(r, c.now)
			data.Settled, data.Rest, data.Behind = payable.Settled, payable.Rest, payable.Behind
			data.Dealt, data.Refunds = payable.Dealt, payable.Refunds
			return err
		},
		func() (err error) { data.Keep, err = kernelread.AmountToKeep(r, c.rates); return },
	} {
		if err := load(); err != nil {
			return coverformula.Context{}, err
		}
	}
	context := coverformula.Context{
		Base: engineenv.Vars(data), Txns: *figures.Ledger, Accounts: data.Accounts, Rates: c.rates, Now: c.now, WeekStart: c.weekStart,
		PayCycleAnchor: c.payday, Defs: data.CustomDefs, Categories: data.Categories, Recurring: data.Recurring, PoolRollover: c.pooled, HouseholdMethod: c.method,
	}
	return context.WithBudgets(data.Budgets), nil
}
