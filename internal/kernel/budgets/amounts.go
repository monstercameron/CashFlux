// SPDX-License-Identifier: MIT

package budgets

import (
	"context"
	"slices"
	"time"

	"github.com/monstercameron/CashFlux/internal/budgeting"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernelread"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/monthclose"
)

func (s service) SavePlan(ctx context.Context, plan Plan) (kernel.Receipt, error) {
	return s.do(ctx, "budgets.savePlan", func(tx *kernel.Tx) error {
		in, err := s.saved(tx, plan.Day)
		if err != nil {
			return err
		}
		in.lenient = true
		for _, change := range plan.Changes {
			if err := in.changeAmount(tx, change); err != nil {
				return err
			}
		}
		for _, draft := range plan.New {
			if _, err := in.add(tx, draft); err != nil {
				return err
			}
		}
		for _, nc := range plan.Needs {
			if err := changeCategoryNeed(tx, nc); err != nil {
				return err
			}
		}
		return nil
	})
}

func changeCategoryNeed(tx *kernel.Tx, nc NeedChange) error {
	c, err := kernel.RequireStamp(tx, kernel.Categories, nc.CategoryID, nc.Stamp)
	if err != nil {
		return err
	}
	switch nc.Part {
	case Needs:
		c.Need = domain.NeedNeed
	case Wants:
		c.Need = domain.NeedWant
	default:
		var problems kernel.Problems
		problems.Add("part", ProblemClass)
		return problems.Err()
	}
	return kernel.Put(tx, kernel.Categories, c)
}

func (in saved) changeAmount(tx *kernel.Tx, change Change) error {
	b, err := kernel.RequireStamp(tx, kernel.Budgets, change.ID, change.Stamp)
	if err != nil {
		return err
	}
	if !b.EndedOn.IsZero() {
		return kernel.ErrNotFound
	}
	b = b.WithBaseCurrency(in.base)
	in.calendar = in.planned(b)
	current, err := in.standing(b)
	if err != nil {
		return err
	}
	keeps := change.Amount == money.Money{} && len(change.AlsoCountIDs) > 0
	var problems kernel.Problems
	switch {
	case keeps:
	case change.Amount.Currency != b.Limit.Currency:
		problems.Add("amount", ProblemCurrency, b.Limit.Currency)
	case change.Amount.IsNegative():
		problems.Add("amount", ProblemAmount)
	case change.Amount.ExceedsMax():
		problems.Add("amount", ProblemTooLarge)
	}
	if len(change.AlsoCountIDs) > 0 {
		in.setCounted(tx, &problems, &b, Draft{
			CategoryIDs: slices.Concat(b.TrackedCategoryIDs(), change.AlsoCountIDs), Tags: b.TrackedTags, Saving: b.IsSaving(),
		}, b)
	}
	if err := problems.Err(); err != nil {
		return err
	}
	latest, err := latestBaseInMonth(b, in.of(b).day, in.weekStart, in.payday)
	if err != nil {
		return err
	}
	if !keeps && (change.Amount != current || change.Amount != latest) {
		if b, err = in.newAmount(b, change.Amount.Amount); err != nil {
			return err
		}
	}
	return kernel.Put(tx, kernel.Budgets, b)
}

func (s service) AdjustAll(ctx context.Context, adjustment Adjustment) (Adjusted, error) {
	var count int
	receipt, err := s.do(ctx, "budgets.adjustAll", func(tx *kernel.Tx) error {
		preview, in, err := s.adjusted(tx, adjustment)
		if err != nil {
			return err
		}
		count = len(preview.Lines)
		for _, line := range preview.Lines {
			b, err := kernel.RequireStamp(tx, kernel.Budgets, line.Budget.ID, adjustment.Stamps[line.Budget.ID])
			if err != nil {
				return err
			}
			if !b.EndedOn.IsZero() {
				return kernel.ErrNotFound
			}
			b = b.WithBaseCurrency(in.base)
			if adjustment.ForGood {
				b, err = in.newAmount(b, line.After)
			} else {
				b, err = b.WithPeriodBoostChecked(in.of(b).start(b), line.Delta())
			}
			if err != nil {
				return err
			}
			if err := kernel.Put(tx, kernel.Budgets, b); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return Adjusted{}, err
	}
	return Adjusted{Receipt: receipt, Budgets: count}, nil
}

func (s service) adjusted(r kernel.Reader, adjustment Adjustment) (budgeting.AdjustPreview, calendar, error) {
	fail := func(err error) (budgeting.AdjustPreview, calendar, error) {
		return budgeting.AdjustPreview{}, calendar{}, err
	}
	var problems kernel.Problems
	if h := adjustment.Hundredths; h == 0 || h < budgeting.AdjustMinPct*100 || h > budgeting.AdjustMaxPct*100 {
		problems.Add("percent", ProblemPercent)
		return fail(problems.Err())
	}
	in, err := s.view(r, adjustment.Day)
	if err != nil {
		return fail(err)
	}
	figures, err := in.figures(r)
	if err != nil {
		return fail(err)
	}
	all, err := kernelread.LiveBudgets(r)
	if err != nil {
		return fail(err)
	}
	member, err := in.member(r, adjustment.MemberID)
	if err != nil {
		return fail(err)
	}
	budgets, overlays, err := in.adjustable(budgeting.ViewBudgets(all, member), figures, adjustment.ForGood)
	if err != nil {
		return fail(err)
	}
	scope := budgeting.AdjustThisPeriod
	if adjustment.ForGood {
		scope = budgeting.AdjustEveryPeriod
	}
	preview := budgeting.AdjustAllPreviewBPS(budgets, int64(adjustment.Hundredths), scope, overlays)
	if preview.Error != nil {
		return fail(preview.Error)
	}
	if len(preview.Lines) == 0 {
		problems.Add("percent", ProblemNothingLeft)
	}
	for _, line := range preview.Lines {
		if money.New(line.After, line.Budget.Limit.Currency).ExceedsMax() {
			problems.Add("amount", ProblemTooLarge)
			break
		}
	}
	return preview, in, problems.Err()
}

// adjustable prepares budgets for a change by the same percentage: each with the amount it has in its period
// on the day, and beside them what stands on top of it.
func (c calendar) adjustable(all []domain.Budget, figures budgeting.ViewInput, forGood bool) ([]domain.Budget, budgeting.AdjustOverlays, error) {
	budgets := make([]domain.Budget, len(all))
	for i, b := range all {
		budgets[i] = b.WithBaseCurrency(c.base)
	}
	overlays := budgeting.AdjustOverlaysAt(budgets, figures)
	for i, b := range budgets {
		budgets[i].Period = budgeting.RhythmOn(b, c.of(b).day)
		if forGood {
			base, err := c.standing(b)
			if err != nil {
				return nil, nil, err
			}
			budgets[i].Limit = base
			continue
		}
		start, end := c.of(b).rangeOf(b)
		win, err := budgeting.ActivePeriod(b, start, end)
		if err != nil {
			return nil, nil, err
		}
		budgets[i].Limit = win.Base
	}
	return budgets, overlays, nil
}

func (s service) Raise(ctx context.Context, raise Raise) (kernel.Receipt, error) {
	return s.do(ctx, "budgets.raise", func(tx *kernel.Tx) error {
		b, in, err := s.open(tx, raise.ID, raise.Stamp, raise.Day)
		if err != nil {
			return err
		}
		var problems kernel.Problems
		if b.TrackingOnly {
			problems.Add("", ProblemSource)
		} else if raise.Amount.Currency != b.Limit.Currency {
			problems.Add("amount", ProblemCurrency, b.Limit.Currency)
		} else if !raise.Amount.IsPositive() {
			problems.Add("amount", ProblemAmount)
		} else if raise.Amount.ExceedsMax() {
			problems.Add("amount", ProblemTooLarge)
		}
		notBegun(&problems, b, in.period())
		if err := problems.Err(); err != nil {
			return err
		}
		if !raise.ForGood {
			b, err = in.raisedThisPeriod(b, raise.Amount.Amount)
		} else {
			b, err = in.raisedForGood(b, raise.Amount.Amount)
		}
		if err != nil {
			return err
		}
		return kernel.Put(tx, kernel.Budgets, b)
	})
}

// notBegun refuses money for a budget in a period that is over before the budget begins: no page would show it.
func notBegun(problems *kernel.Problems, b domain.Budget, p budgeting.ViewPeriod) {
	start, end := budgeting.RangeOn(b, p.Own(b).Anchor, p.WeekStart, p.PayCycleAnchor)
	if _, active := budgeting.ActiveRange(b, start, end); !active {
		problems.Add("", ProblemNotBegun, b.Name, dateutil.DayStart(b.EffectiveFrom))
	}
}

func (in calendar) raisedThisPeriod(b domain.Budget, by int64) (domain.Budget, error) {
	start, end := in.rangeOf(b)
	win, err := budgeting.ActivePeriod(b, start, end)
	if err != nil {
		return b, err
	}
	base := win.Base
	b, err = b.WithPeriodBoostChecked(start, by)
	if err != nil {
		return b, tooLarge()
	}
	key := start.Format(time.DateOnly)
	boost := b.PeriodBoosts[key]
	effective, err := money.Add(base.Amount, boost)
	if err != nil ||
		money.New(boost, b.Limit.Currency).ExceedsMax() ||
		money.New(b.PeriodTopups[key], b.Limit.Currency).ExceedsMax() ||
		money.New(effective, b.Limit.Currency).ExceedsMax() {
		return b, tooLarge()
	}
	return b, nil
}

func (in calendar) raisedForGood(b domain.Budget, by int64) (domain.Budget, error) {
	base, err := in.standing(b)
	if err != nil {
		return b, err
	}
	amount, err := money.Add(base.Amount, by)
	if err != nil || money.New(amount, b.Limit.Currency).ExceedsMax() {
		return b, tooLarge()
	}
	if boost := b.PeriodBoost(in.start(b)); boost > 0 {
		effective, err := money.Add(amount, boost)
		if err != nil || money.New(effective, b.Limit.Currency).ExceedsMax() {
			return b, tooLarge()
		}
	}
	return in.newAmount(b, amount)
}

func tooLarge() error {
	var problems kernel.Problems
	problems.Add("amount", ProblemTooLarge)
	return problems.Err()
}

func (s service) open(tx *kernel.Tx, id string, stamp kernel.Stamp, day time.Time) (domain.Budget, calendar, error) {
	b, err := kernel.RequireStamp(tx, kernel.Budgets, id, stamp)
	if err != nil {
		return b, calendar{}, err
	}
	if !b.EndedOn.IsZero() {
		return b, calendar{}, kernel.ErrNotFound
	}
	in, err := s.view(tx, day)
	return b.WithBaseCurrency(in.base), in.of(b), err
}

func (s service) Release(ctx context.Context, id string, stamp kernel.Stamp, day time.Time) (kernel.Receipt, error) {
	return s.do(ctx, "budgets.release", func(tx *kernel.Tx) error {
		b, in, err := s.open(tx, id, stamp, day)
		if err != nil {
			return err
		}
		figures, err := in.figures(tx)
		if err != nil {
			return err
		}
		var problems kernel.Problems
		view := budgeting.EvaluateViewBudget(b, figures)
		var left money.Money
		if view.Valid {
			left, err = budgeting.StatusLeft(view.Status)
			if err != nil {
				return err
			}
		}
		switch {
		case !view.Valid:
			problems.Add("", ProblemUnavailable, b.Name)
		case b.IsSaving() || b.TrackingOnly || !left.IsPositive() || !dateutil.DayStart(in.now).Before(view.End):
			problems.Add("", ProblemNothingLeft)
		}
		if err := problems.Err(); err != nil {
			return err
		}
		b, err = b.WithPeriodBoostChecked(in.start(b), -left.Amount)
		if err != nil {
			return err
		}
		return kernel.Put(tx, kernel.Budgets, b)
	})
}

func (s service) CopyRaises(ctx context.Context, day time.Time, ids []string) (kernel.Receipt, error) {
	return s.do(ctx, "budgets.copyRaises", func(tx *kernel.Tx) error {
		in, err := s.view(tx, day)
		if err != nil {
			return err
		}
		budgets, err := kernelread.LiveBudgets(tx)
		if err != nil {
			return err
		}
		budgets = slices.DeleteFunc(budgets, func(b domain.Budget) bool { return !slices.Contains(ids, b.ID) })
		writes, err := monthclose.ApplyCopyBoosts(budgets, in.raisePeriods, nil)
		if err != nil {
			return err
		}
		for _, b := range writes {
			if err := kernel.Put(tx, kernel.Budgets, b); err != nil {
				return err
			}
		}
		return nil
	})
}
