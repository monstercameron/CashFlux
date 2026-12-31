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
		poolLedgers, err := s.preparePoolDraws(tx, in, cover, planned)
		if err != nil {
			return err
		}
		for _, move := range cover.Moves {
			if b, err := kernel.RequireStamp(tx, kernel.Budgets, move.ToID, move.Stamp); err != nil {
				return err
			} else if !b.EndedOn.IsZero() {
				return kernel.ErrNotFound
			}
			if err := applyMove(planned, touched, move, cover.ForGood, figures); err != nil {
				return err
			}
		}
		for _, id := range slices.Sorted(maps.Keys(touched)) {
			b, before := planned[id], stored[id].WithBaseCurrency(in.base)
			if cover.ForGood {
				covered := b.CoveredAt
				if b, err = in.movedForGood(before, b.Limit); err != nil {
					return err
				}
				b.CoveredAt = covered
			}
			if err := kernel.Put(tx, kernel.Budgets, b); err != nil {
				return err
			}
		}
		affected := make(map[string]bool, len(poolLedgers))
		for _, cur := range slices.Sorted(maps.Keys(poolLedgers)) {
			if err := writePoolLedger(tx, poolLedgers[cur]); err != nil {
				return err
			}
			affected[cur] = true
		}
		for _, id := range slices.Sorted(maps.Keys(touched)) {
			if budgetEverPooled(stored[id]) || budgetEverPooled(planned[id]) {
				affected[stored[id].WithBaseCurrency(in.base).Limit.Currency] = true
				affected[planned[id].WithBaseCurrency(in.base).Limit.Currency] = true
			}
		}
		return s.checkPoolCheckpoints(tx, in, slices.Sorted(maps.Keys(affected)))
	})
}

func (s service) preparePoolDraws(tx *kernel.Tx, in calendar, cover Cover, planned map[string]domain.Budget) (map[string]domain.OverflowPoolLedger, error) {
	if !slices.ContainsFunc(cover.Moves, func(m Move) bool { return m.FromPool.IsPositive() }) {
		return nil, nil
	}
	if cover.ForGood {
		var problems kernel.Problems
		problems.Add("", ProblemPoolPermanent)
		return nil, problems.Err()
	}
	drawDay := dateutil.DayStart(in.day)
	if today := dateutil.DayStart(in.now); drawDay.After(today) {
		drawDay = today
	}
	snap, err := s.loadPool(tx, in, drawDay)
	if err != nil {
		return nil, err
	}
	avail := make(map[string]int64, len(snap.positions))
	for cur, pos := range snap.positions {
		avail[cur] = pos.Available
	}
	ledgers := make(map[string]domain.OverflowPoolLedger)
	for _, move := range cover.Moves {
		if !move.FromPool.IsPositive() {
			continue
		}
		to, exists := planned[move.ToID]
		if !exists || !to.EndedOn.IsZero() || to.IsSaving() || to.TrackingOnly {
			continue
		}
		to = to.WithBaseCurrency(in.base)
		cur := move.FromPool.Currency
		if cur != to.Limit.Currency {
			continue // checkMove reports ProblemCurrency.
		}
		if stamp, ok := cover.PoolStamps[cur]; !ok || stamp != snap.stamps[cur] {
			return nil, kernel.ErrConflict
		}
		if len(snap.missing[cur]) > 0 {
			var problems kernel.Problems
			problems.Add("", ProblemPoolIncomplete, cur)
			return nil, problems.Err()
		}
		if move.FromPool.Amount > avail[cur] {
			var problems kernel.Problems
			problems.Add("", ProblemPoolShort, money.New(avail[cur], cur))
			return nil, problems.Err()
		}
		avail[cur] -= move.FromPool.Amount
		ledger, loaded := ledgers[cur]
		if !loaded {
			ledger, _, _, err = readPoolLedgerRaw(tx, cur)
			if err != nil {
				return nil, err
			}
			ledger.Currency = cur
		}
		start, _ := budgeting.RangeOn(to, in.of(to).day, in.weekStart, in.payday)
		ledger.Draws = append(ledger.Draws, domain.OverflowDraw{
			ID: kernel.NewID(), BudgetID: to.ID, BudgetName: to.Name,
			PeriodStart: start.Format(time.DateOnly), At: drawDay, AmountMinor: move.FromPool.Amount,
		})
		ledgers[cur] = ledger
	}
	return ledgers, nil
}

// movedForGood changes a budget for good by what the moves changed the amount of its period on the day by. limit
// is that amount after them.
func (c calendar) movedForGood(b domain.Budget, limit money.Money) (domain.Budget, error) {
	start, end := c.of(b).rangeOf(b)
	base, err := budgeting.BaseInPeriod(b, start, end)
	if err != nil {
		return b, err
	}
	more, err := limit.Sub(base)
	if err != nil || more.IsZero() {
		return b, err
	}
	amount, err := c.standing(b)
	if err == nil {
		amount, err = amount.Add(more)
	}
	if err != nil {
		return b, err
	}
	return c.newAmount(b, amount.Amount)
}

// applyMove changes the budgets a move touches in planned. Each move sees the ones before it, so
// two cannot spend the same money.
func applyMove(planned map[string]domain.Budget, touched map[string]bool, move Move, forGood bool, in budgeting.ViewInput) error {
	to := planned[move.ToID].WithBaseCurrency(in.Base)
	if err := checkMove(planned, to, move, forGood, in); err != nil {
		return err
	}
	list := slices.Collect(maps.Values(planned))
	request := budgeting.CoverRequest{DestinationID: move.ToID, Shares: move.From, FromPool: move.FromPool, BorrowNext: move.FromNext, Permanent: forGood}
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
	hasSource := len(move.From) > 0 || !move.FromPool.IsZero()
	if to.IsSaving() || to.TrackingOnly || (!hasSource && move.FromNext.IsZero()) || (hasSource && !move.FromNext.IsZero()) {
		problems.Add("", ProblemSource)
	}
	notBegun(&problems, to, in.Period)
	if move.FromPool.Amount != 0 {
		switch {
		case forGood:
			problems.Add("", ProblemPoolPermanent)
		case move.FromPool.IsNegative():
			problems.Add("", ProblemAmount)
		case move.FromPool.Currency != to.Limit.Currency:
			problems.Add("", ProblemCurrency, to.Limit.Currency)
		}
	}
	if !move.FromNext.IsZero() {
		switch {
		case in.CarriesOn(to, in.Period.Own(to).Anchor) || in.PoolsOn(to, in.Period.Own(to).Anchor) || in.PoolRollover || forGood:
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
			fromStart, fromEnd := budgeting.RangeOn(from, in.Period.Own(from).Anchor, in.Period.WeekStart, in.Period.PayCycleAnchor)
			base, err := budgeting.BaseInPeriod(from, fromStart, fromEnd)
			standing, standingErr := budgeting.StandingAmount(from, in.Period.Own(from).Anchor, in.Period.WeekStart, in.Period.PayCycleAnchor)
			if err == nil && standingErr == nil {
				free.Amount = min(free.Amount, max(min(base.Amount, standing.Amount)-1, 0)) // Something has to stay in every later period.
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

// formulas gives the formulas of a cover the figures of the month of the day, by the names and with the values
// that Studio and automations have.
func (c calendar) formulas(r kernel.Reader, cover domain.RecurringCover) (coverformula.Context, error) {
	figures, err := c.figures(r)
	if err != nil {
		return coverformula.Context{}, err
	}
	out := coverformula.Context{
		Txns: *figures.Ledger, Accounts: figures.Accounts, Rates: c.rates, Now: c.now, WeekStart: c.weekStart, PayCycleAnchor: c.payday,
		Categories: figures.Categories, Recurring: figures.Recurring, PoolRollover: c.pooled, HouseholdMethod: c.method,
		StillDue: figures.StillDue, Given: figures.Given, Matched: figures.Matched,
	}
	written := strings.TrimSpace(cover.AmountFormula) != "" ||
		slices.ContainsFunc(cover.Sources, func(s domain.CoverShare) bool { return strings.TrimSpace(s.WeightFormula) != "" })
	if !written {
		return out, nil
	}
	if out.Defs, err = kernel.List(r, kernel.CustomFields); err != nil {
		return coverformula.Context{}, err
	}
	names, err := kernelread.Conditions(r, c.moment)
	if err != nil {
		return coverformula.Context{}, err
	}
	out.Base = names.Vars
	out.Calls, err = kernelread.Calls(r)
	return out, err
}
