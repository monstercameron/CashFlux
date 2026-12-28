// SPDX-License-Identifier: MIT

package goals

import (
	"context"
	"fmt"
	"time"

	"github.com/monstercameron/CashFlux/internal/budgeting"
	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/emergencyfund"
	"github.com/monstercameron/CashFlux/internal/goalplan"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernelread"
	"github.com/monstercameron/CashFlux/internal/kernelread/goalbook"
	"github.com/monstercameron/CashFlux/internal/money"
)

// growthYears is how long money should have to make up for a loss.
const growthYears = 3

func (s service) Outcome(ctx context.Context, asked OutcomeAsk) (Outcome, error) {
	return ask(ctx, s, func(in look) (Outcome, error) {
		if asked.Draft != nil {
			return in.draftOutcome(*asked.Draft)
		}
		goal, ok := in.Goal(asked.GoalID)
		if !ok {
			if _, err := goalbook.Require(in.r, asked.GoalID, in.Today); err != nil {
				return Outcome{}, err
			}
			return Outcome{}, nil
		}
		tried, _ := in.saved(goal.ID)
		switch {
		case !asked.PausedUntil.IsZero():
			until := dateutil.CalendarDayUTC(asked.PausedUntil)
			if !until.After(in.Today) {
				return Outcome{}, nil
			}
			tried = tried.WaitUntil(in.Today, until)
		case asked.Extra != nil:
			if asked.Extra.Currency != goalCurrency(tried) {
				return Outcome{}, nil
			}
			if asked.Extra.IsNegative() {
				return Outcome{}, problem("amount", ProblemMonthly)
			}
			if asked.Extra.ExceedsMax() {
				return Outcome{}, problem("amount", ProblemTooLarge)
			}
			total, err := goal.Bills.Add(*asked.Extra)
			if err != nil || total.ExceedsMax() {
				return Outcome{}, problem("amount", ProblemTooLarge)
			}
			if total.IsZero() {
				return Outcome{Kind: Never}, nil
			}
			tried.MonthlyContribution = total
			out, err := in.try(tried)
			out.Total = &total
			return out, err
		case asked.Monthly == nil || asked.Monthly.Currency != goalCurrency(tried):
			return Outcome{}, nil
		case asked.Monthly.IsNegative(), asked.ToSave && asked.Monthly.IsZero():
			return Outcome{}, problem("amount", ProblemMonthly)
		case asked.Monthly.ExceedsMax():
			return Outcome{}, problem("amount", ProblemTooLarge)
		case asked.Monthly.IsZero():
			return Outcome{Kind: Never}, nil
		default:
			tried.MonthlyContribution = *asked.Monthly
		}
		return in.try(tried)
	})
}

// draftOutcome tries what a form shows as far as it is filled in.
func (in look) draftOutcome(d Draft) (Outcome, error) {
	var out Outcome
	var err error
	if d.Measure != Money {
		return out, nil
	}
	if d.Target != nil && d.Target.IsPositive() && d.Target.Currency == d.Currency && d.Currency != "" {
		// A new goal comes last. Its id stands in for one that is not there yet.
		goal := domain.Goal{ID: d.ID, FundingOrder: len(in.All) + 1, CurrentAmount: money.Zero(d.Currency)}
		goal.CreatedAt = in.Today
		if before, ok := in.Goal(d.ID); ok {
			goal, _ = in.saved(d.ID)
			_, did := in.Debt(goal)
			goal.AccountID = d.AccountID
			if _, does := in.Debt(goal); did && !does {
				amount, _ := goalplan.PaidAmount(before.Goal)
				goal = parted(goal, amount)
			}
		}
		goal.AccountID = d.AccountID
		if goalCurrency(goal) == d.Currency {
			var ignored kernel.Problems
			amounts(&ignored, &goal, d)
			goal.TargetDate = time.Time{}
			if !d.Day.IsZero() {
				goal.TargetDate = dateutil.CalendarDayUTC(d.Day)
			}
			if ignored.Err() == nil {
				if out, err = in.try(goal); err != nil {
					return out, err
				}
			}
		}
	}
	if d.Idea == IdeaEmergency && in.Month.Known() {
		out.Basics, err = in.basics(d.Currency)
	}
	out.GrowthRisky = d.Growth != nil && *d.Growth > 0 && !d.Day.IsZero() &&
		dateutil.CalendarDayUTC(d.Day).Before(in.Today.AddDate(growthYears, 0, 0))
	return out, err
}

// try compares a goal as it is now with how it would be.
func (in look) try(goal domain.Goal) (Outcome, error) {
	after, err := in.with(goal)
	if err != nil {
		return Outcome{}, err
	}
	return in.compare(after, goal)
}

func (in look) compare(after look, goal domain.Goal) (Outcome, error) {
	g, _ := after.Goal(goal.ID)
	if !g.Known() || g.Archived || g.Reached() || !g.Goes() {
		return Outcome{}, nil
	}
	out := Outcome{}
	if !g.TargetDate.IsZero() {
		out.Monthly, out.Flat = g.ByDay, g.Flat
	}
	if after.judged && g.Active() && g.Part != nil {
		if over := g.Asks().Amount - after.gets[g.ID].Amount; over > 0 { // neither is below zero
			out.TooMuch = ptr(money.New(over, g.Part.Currency))
		}
	}
	// Both months are found the same way, so that the same amount is never sooner or later than itself.
	month := look.planned
	if g.Active() && out.TooMuch == nil {
		month = look.finish
	}
	var err error
	if now, ok := in.Goal(goal.ID); ok {
		if out.Before, err = month(in, now); err != nil {
			return out, err
		}
	}
	if out.Finish, err = month(after, g); err != nil {
		return out, err
	}
	switch months := monthsBetween(out.Before, out.Finish); {
	case out.Finish.IsZero():
		out.Kind = Never
	case out.Before.IsZero():
		out.Kind = ReachedIn
	case months < 0:
		out.Kind, out.Months = Sooner, -months
	case months > 0:
		out.Kind, out.Months = Later, months
	default:
		out.Kind = Same
	}
	return out, nil
}

// finish is the first day of the month a goal is reached in with what it gets, or zero.
func (in look) finish(g goalplan.Goal) (time.Time, error) {
	p, err := in.going(g)
	return p.month(), err
}

// planned is the first day of the month a goal is reached in with all of its part, or zero.
func (in look) planned(g goalplan.Goal) (time.Time, error) {
	if !g.Known() || !g.Goes() || g.Reached() || g.Archived {
		return time.Time{}, nil
	}
	p, err := in.pathOf(g, g.Takes())
	return p.month(), err
}

func monthsBetween(from, to time.Time) int {
	return (to.Year()-from.Year())*12 + int(to.Month()-from.Month())
}

// basics is what the household spends on its essentials in a month: the one figure emergency funds
// are sized by everywhere. It is nil when that is not known.
func (in look) basics(code string) (*Basics, error) {
	recurring, err := kernelread.Recurring(in.r)
	if err != nil {
		return nil, err
	}
	categories, err := kernel.List(in.r, kernel.Categories)
	if err != nil {
		return nil, err
	}
	links, err := kernel.List(in.r, kernel.TxnLinks)
	if err != nil {
		return nil, err
	}
	basis, err := emergencyfund.Derive(emergencyfund.Records{Recurring: recurring, Accounts: in.Accounts, Categories: categories,
		Ledger: budgeting.NewNettedLedgerAsOf(in.Transactions, in.Today, links), Rates: in.Rates, Now: in.Today})
	if currency.NoRate(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	month, err := basis.EssentialMonthlyMinorChecked()
	if err != nil || month <= 0 || basis.Months == 0 {
		return nil, err
	}
	var out Basics
	for times, to := range map[int64]*money.Money{1: &out.Month, 3: &out.Three, 6: &out.Six} {
		amount, err := money.Mul(month, times)
		if err != nil {
			return nil, err
		}
		there, err := in.Rates.Convert(money.New(amount, in.Rates.Base), code)
		if currency.NoRate(err) {
			return nil, nil
		}
		if err != nil {
			return nil, err
		}
		if *to, err = wholeUnit(there, in.Rates.TwoDecimals); err != nil {
			return nil, err
		}
	}
	return &out, nil
}

// wholeUnit rounds an amount up to a whole unit of its currency.
func wholeUnit(amount money.Money, in currency.Units) (money.Money, error) {
	unit := in.Whole(amount.Currency)
	units, err := money.CeilDiv(amount.Amount, unit)
	if err == nil {
		units, err = money.Mul(units, unit)
	}
	if err != nil {
		return amount, fmt.Errorf("goals: round up: %w", err)
	}
	return money.New(units, amount.Currency), nil
}
