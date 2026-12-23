// SPDX-License-Identifier: MIT

package budgets

import (
	"context"
	"errors"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/monstercameron/CashFlux/internal/budgeting"
	"github.com/monstercameron/CashFlux/internal/coverformula"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/engineenv"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernelread"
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
		for _, move := range cover.Moves {
			if _, err := kernel.RequireStamp(tx, kernel.Budgets, move.ToID, move.Stamp); err != nil {
				return err
			}
			if err := applyMove(planned, move, cover.ForGood, figures); err != nil {
				return err
			}
		}
		for _, id := range slices.Sorted(maps.Keys(planned)) {
			b, before := planned[id], stored[id].WithBaseCurrency(in.base)
			if cover.ForGood && b.Limit != before.Limit {
				covered := b.CoveredAt
				if b, err = budgeting.LimitFrom(before, b.Limit.Amount, in.day, in.weekStart, in.payday); err != nil {
					return err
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
func applyMove(planned map[string]domain.Budget, move Move, forGood bool, in budgeting.ViewInput) error {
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
	}
	return nil
}

func checkMove(planned map[string]domain.Budget, to domain.Budget, move Move, forGood bool, in budgeting.ViewInput) error {
	var problems kernel.Problems
	if to.IsSaving() || (len(move.From) == 0) == move.FromNext.IsZero() {
		problems.Add("", ProblemSource)
	}
	if !move.FromNext.IsZero() {
		switch {
		case to.Rollover || in.PoolRollover || forGood:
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
		case !exists || id == move.ToID || from.IsSaving():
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
		} else if amount.Amount > funds.Free.Amount {
			problems.Add("", ProblemSourceShort, from.Name, funds.Free)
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

func (s service) ApplyStandingCovers(ctx context.Context) (kernel.Receipt, error) {
	return s.k.Do(ctx, kernel.Command{Name: "budgets.applyStandingCovers", Needs: kernel.Automatic, Plan: func(tx *kernel.Tx) error {
		budgets, err := kernel.List(tx, kernel.Budgets)
		if err != nil {
			return err
		}
		for _, b := range budgets {
			if b.RecurringCover == nil || len(b.RecurringCover.Sources) == 0 {
				continue
			}
			if err := s.standingCover(tx, b.ID); err != nil {
				if tx.Context().Err() != nil || errors.Is(err, kernel.ErrStale) {
					return err
				}
				tx.Notify(NoticeStandingCover, b.Name)
			}
		}
		return nil
	}})
}

// standingCover does one budget's repeating cover unless its period already had it. An amount from
// a formula settles the period that has just ended, so the formula sees the final figures.
func (s service) standingCover(tx *kernel.Tx, id string) error {
	b, err := kernel.Require(tx, kernel.Budgets, id)
	if err != nil {
		return err
	}
	in, err := s.view(tx, time.Time{})
	if err != nil {
		return err
	}
	in.now = dateutil.WallClockUTC(in.now)
	if strings.TrimSpace(b.RecurringCover.AmountFormula) != "" {
		in.now = in.start(b.Period).Add(-time.Nanosecond)
		in.day = dateutil.DayStart(in.now)
	}
	key := in.start(b.Period).Format(time.DateOnly)
	if b.RecurringCover.LastAppliedPeriod == key {
		return nil
	}
	formulas, err := in.formulas(tx)
	if err != nil {
		return err
	}
	budgets, err := kernel.List(tx, kernel.Budgets)
	if err != nil {
		return err
	}
	shares, err := budgeting.StandingCoverShares(b, budgets, formulas.ViewInput(), formulas)
	if err != nil {
		return err
	}
	writes, err := budgeting.PlanCover(budgets, []budgeting.CoverRequest{{DestinationID: id, Shares: shares}}, formulas.ViewInput())
	if err != nil {
		return err
	}
	if !slices.ContainsFunc(writes, func(w domain.Budget) bool { return w.ID == id }) {
		writes = append(writes, b)
	}
	for _, write := range writes {
		if write.ID == id {
			cover := *write.RecurringCover
			cover.LastAppliedPeriod = key
			write.RecurringCover = &cover
		}
		if err := kernel.Put(tx, kernel.Budgets, write); err != nil {
			return err
		}
	}
	return nil
}

// formulas gives cover formulas the household's figures for the month of the day.
func (c calendar) formulas(r kernel.Reader) (coverformula.Context, error) {
	figures, err := c.figures(r)
	if err != nil {
		return coverformula.Context{}, err
	}
	data := engineenv.Data{
		Ledger: *figures.Ledger, Transactions: figures.Transactions, Recurring: figures.Recurring, Categories: figures.Categories,
		Rates: c.rates, Now: c.now, WeekStart: c.weekStart,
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
			data.Settled, data.Rest = payable.Settled, payable.Rest
			return err
		},
		func() (err error) { data.Keep, err = kernelread.AmountToKeep(r, c.rates); return },
	} {
		if err := load(); err != nil {
			return coverformula.Context{}, err
		}
	}
	return coverformula.Context{
		Base: engineenv.Vars(data), Txns: *figures.Ledger, Rates: c.rates, Now: c.now, WeekStart: c.weekStart,
		PayCycleAnchor: c.payday, Defs: data.CustomDefs, Categories: data.Categories, Recurring: data.Recurring, PoolRollover: c.pooled,
	}, nil
}
