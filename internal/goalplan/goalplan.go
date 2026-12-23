// SPDX-License-Identifier: MIT

// Package goalplan works out what goals need this month, what is free for them, and who gets it.
// Goals, Home, Budgets and Allocate call it, so that all of them show the same amounts.
//
// The month's part of a goal is the amount a person set, or the least amount that, set aside in every
// month left, brings what it had at the start of the month to the target. That is what was missing
// divided by the months, and less when the goal counts on growth. What is set aside during the month is taken off that part, so a
// part that is done is not asked for again (#591). formal/lean/CashFlux/Goals.lean proves that equal
// parts reach the target in time and that sharing out never gives more than there is.
package goalplan

import (
	"errors"
	"slices"
	"time"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/goalinterest"
	"github.com/monstercameron/CashFlux/internal/money"
)

// Goal is what a goal about money has and needs on a day. Amounts are in the currency of its
// target.
type Goal struct {
	domain.Goal
	// Missing are the currencies without a rate, sorted. The amounts below are zero then, because
	// nothing is known.
	Missing []string
	// Have is what is set aside for it in all places together.
	Have money.Money
	// ToGo is what it lacks, and never below zero.
	ToGo money.Money
	// Part is the month's part, and nil for a goal without a day and without an amount a month. For
	// a paused goal it is the part of the month in which the pause ends.
	Part *money.Money
	// ByDay is what has to be set aside each month to have the target by its day, or nil without a
	// day. It differs from Part when a person set an amount a month.
	ByDay *money.Money
	// Flat is what ByDay would be if the money did not grow. Nil without a day, and for a goal that
	// names no growth.
	Flat *money.Money
	// Aside is what was set aside since the first of the month, less what was taken out. It can be
	// below zero.
	Aside money.Money
	// Later is what Part becomes with the next month when the goal has a day and purchases took money out
	// of it this month, or brought some back. This month's part stays what it was, so what was spent is
	// spread over the months after it. Nil when nothing was spent, and when a person set an amount a month:
	// that one stays.
	Later *money.Money
	// Used is what purchases took out of the goal since the first of the month, less what came back. It is
	// below zero when more came back.
	Used money.Money
	// Needs is what is still to be set aside this month. It is zero for a goal that is not active.
	Needs money.Money
	// Paused is set when it starts again after today.
	Paused bool
}

// Known reports whether the amounts of the goal are known.
func (g Goal) Known() bool { return len(g.Missing) == 0 }

// Reached reports whether the goal has its target.
func (g Goal) Reached() bool { return g.Known() && g.Have.Amount >= g.TargetAmount.Amount }

// Active reports whether the goal asks for money: it is not finished, reached or paused. One whose
// amounts are not known is active, and asks for nothing that could be named.
func (g Goal) Active() bool { return !g.Archived && !g.Paused && !g.Reached() }

// Of works out a goal about money on a day.
func Of(goal domain.Goal, rates currency.Rates, today time.Time) (Goal, error) {
	code := goal.TargetAmount.Currency
	today = dateutil.CalendarDayUTC(today)
	zero := money.Zero(code)
	g := Goal{Goal: goal, Have: zero, ToGo: zero, Aside: zero, Used: zero, Needs: zero,
		Paused: dateutil.CalendarDayUTC(goal.PausedUntil).After(today) && !goal.PausedUntil.IsZero()}

	var err error
	if g.Have, g.Missing, err = Sum(has(goal), code, rates); err != nil {
		return Goal{}, err
	}
	aside, spent := since(goal, dateutil.MonthStart(today))
	var missing []string
	if g.Aside, missing, err = Sum(aside, code, rates); err != nil {
		return Goal{}, err
	}
	g.Missing = append(g.Missing, missing...)
	used, missing, err := Sum(spent, code, rates)
	if err != nil {
		return Goal{}, err
	}
	g.Missing = append(g.Missing, missing...)
	// Without a rate for its own currency it is in no sum of the household and gets no share.
	if _, err := rates.Convert(money.New(1, code), rates.Base); noRate(err) {
		g.Missing = append(g.Missing, code)
	}
	slices.Sort(g.Missing)
	if g.Missing = slices.Compact(g.Missing); len(g.Missing) > 0 {
		g.Have, g.Aside = zero, zero
		return g, nil
	}

	if g.ToGo, err = lacking(goal.TargetAmount, g.Have); err != nil {
		return Goal{}, err
	}
	if g.Paused {
		// Nothing is asked for before the pause ends, so the part starts from what is there now.
		return g, g.asks(g.ToGo, dateutil.CalendarDayUTC(goal.PausedUntil))
	}
	// What it had when the month began: everything since then taken back.
	start, err := g.Have.Sub(g.Aside)
	if err == nil {
		start, err = start.Add(used)
	}
	if err != nil {
		return Goal{}, err
	}
	wanting, err := lacking(goal.TargetAmount, start)
	if err != nil {
		return Goal{}, err
	}
	if err = g.asks(wanting, today); err != nil || g.Part == nil || !g.Active() {
		return g, err
	}
	needs, err := lacking(*g.Part, g.Aside)
	if err != nil {
		return Goal{}, err
	}
	g.Needs = money.New(min(needs.Amount, g.ToGo.Amount), code)
	g.Used = used
	if used.IsZero() || g.ByDay == nil || goal.MonthlyContribution.IsPositive() {
		return g, nil
	}
	g.Later, err = g.later(dateutil.AddMonths(dateutil.MonthStart(today), 1))
	return g, err
}

// later works out the part of the next month when this month's is set aside. It is nil when the goal has
// its target by then.
func (g Goal) later(next time.Time) (*money.Money, error) {
	growth, err := goalinterest.Return(g.ExpectedReturnBips)
	if err != nil {
		return nil, err
	}
	have, err := money.Add(g.Have.Amount, g.Needs.Amount)
	if err != nil {
		return nil, err
	}
	if have, err = grown(have, growth); err != nil {
		return nil, err
	}
	amount, err := Least(have, g.TargetAmount.Amount, MonthsLeft(next, g.TargetDate), growth)
	if err != nil || amount == 0 {
		return nil, err
	}
	m := money.New(amount, g.TargetAmount.Currency)
	return &m, nil
}

// asks works out what the goal asks for each month from a day on, when it lacks an amount then.
func (g *Goal) asks(missing money.Money, from time.Time) error {
	var err error
	if g.Part, g.ByDay, err = part(g.Goal, missing, from); err != nil || g.ByDay == nil || g.ExpectedReturnBips <= 0 {
		return err
	}
	flat := g.Goal
	flat.ExpectedReturnBips = 0
	_, g.Flat, err = part(flat, missing, from)
	return err
}

// Next is what the goal asks for in the months after this one: Later, and otherwise its Part.
func (g Goal) Next() *money.Money {
	if g.Later != nil {
		return g.Later
	}
	return g.Part
}

// Saver returns the goal as it goes on from this month with an amount a month, in its currency. A
// paused one starts with the month in which the pause ends. With its own Part it gets Later in the months
// after this one.
func (g Goal) Saver(monthly int64) (Saver, error) {
	growth, err := goalinterest.Return(g.ExpectedReturnBips)
	if err != nil {
		return Saver{}, err
	}
	first := monthly
	if !g.Paused {
		// What was set aside this month is part of the first amount already.
		first = max(monthly-g.Aside.Amount, 0)
	}
	if g.Later != nil && g.Part != nil && monthly == g.Part.Amount {
		monthly = g.Later.Amount
	}
	return Saver{Have: g.Have.Amount, Target: g.TargetAmount.Amount, First: first, Monthly: monthly, Growth: growth}, nil
}

// StartsOn is the first day of the month from which the goal gets something: this one, or the one
// in which its pause ends.
func (g Goal) StartsOn(today time.Time) time.Time {
	if g.Paused {
		return dateutil.MonthStart(g.PausedUntil)
	}
	return dateutil.MonthStart(today)
}

// All works out every goal about money, in the order a household gives to them.
func All(goals []domain.Goal, rates currency.Rates, today time.Time) ([]Goal, error) {
	var out []Goal
	for _, goal := range Ordered(goals) {
		if !goal.IsFinancial() {
			continue
		}
		g, err := Of(goal, rates, today)
		if err != nil {
			return nil, err
		}
		out = append(out, g)
	}
	return out, nil
}

// MonthsLeft counts this month and every later one whose first day comes before a day. A day in this
// month or before it leaves one. It never counts more months than Path looks ahead.
func MonthsLeft(today, day time.Time) int64 {
	last := dateutil.CalendarDayUTC(day).AddDate(0, 0, -1)
	months := (last.Year()-today.Year())*12 + int(last.Month()) - int(today.Month()) + 1
	return int64(min(max(months, 1), goalinterest.MaxMonths+1))
}

// part is the month's part of a goal that lacks an amount at the start of the month of a day, and
// what its day asks for.
func part(goal domain.Goal, missing money.Money, from time.Time) (part, byDay *money.Money, err error) {
	if !goal.TargetDate.IsZero() {
		growth, err := goalinterest.Return(goal.ExpectedReturnBips)
		if err != nil {
			return nil, nil, err
		}
		had, err := money.Sub(goal.TargetAmount.Amount, missing.Amount)
		if err != nil {
			return nil, nil, err
		}
		amount, err := Least(had, goal.TargetAmount.Amount, MonthsLeft(from, goal.TargetDate), growth)
		if err != nil {
			return nil, nil, err
		}
		m := money.New(amount, missing.Currency)
		byDay = &m
	}
	set := goal.MonthlyContribution
	if !set.IsPositive() {
		return byDay, byDay, nil
	}
	if set.Currency != "" && set.Currency != missing.Currency {
		return nil, nil, errCurrency
	}
	m := money.New(min(set.Amount, missing.Amount), missing.Currency)
	return &m, byDay, nil
}

// PartFrom returns the part a goal had in the month of a day when it had an amount then. It is nil
// for a goal without a part.
func PartFrom(goal domain.Goal, had money.Money, day time.Time) (*money.Money, error) {
	missing, err := lacking(goal.TargetAmount, had)
	if err != nil {
		return nil, err
	}
	monthly, _, err := part(goal, missing, day)
	return monthly, err
}

var errCurrency = errors.New("goalplan: the amount a month is not in the currency of the goal")

// has lists what a goal has in each place.
func has(goal domain.Goal) []money.Money {
	loose := goal.CurrentAmount
	if loose.Currency == "" {
		loose.Currency = goal.TargetAmount.Currency
	}
	amounts := []money.Money{loose}
	for _, a := range goal.Allocations {
		amounts = append(amounts, a.Amount)
	}
	return amounts
}

// since lists what was set aside from a day on, with what was taken out below zero, and what
// purchases took, with what came back below zero. An opening amount was there before.
func since(goal domain.Goal, first time.Time) (aside, spent []money.Money) {
	for _, c := range goal.Contributions {
		if !c.Opening && !dateutil.CalendarDayUTC(c.At).Before(first) {
			aside = append(aside, c.Amount)
		}
	}
	for _, m := range goal.Moves {
		if m.Day.Before(first) {
			continue
		}
		switch m.Kind {
		case domain.GoalMoveOut:
			aside = append(aside, m.Amount.Neg())
		case domain.GoalMoveSpent:
			spent = append(spent, m.Amount)
		case domain.GoalMoveBack:
			spent = append(spent, m.Amount.Neg())
		}
	}
	return aside, spent
}

// Sum adds up amounts of any currency. Those of one currency are added before they are converted.
// It names the currencies without a rate.
func Sum(amounts []money.Money, code string, rates currency.Rates) (total money.Money, missing []string, err error) {
	byCode := map[string]int64{}
	var codes []string
	for _, a := range amounts {
		if a.IsZero() {
			continue
		}
		if _, seen := byCode[a.Currency]; !seen {
			codes = append(codes, a.Currency)
		}
		if byCode[a.Currency], err = money.Add(byCode[a.Currency], a.Amount); err != nil {
			return total, nil, err
		}
	}
	slices.Sort(codes)
	total = money.Zero(code)
	for _, c := range codes {
		converted, err := rates.Convert(money.New(byCode[c], c), code)
		if noRate(err) {
			missing = append(missing, c)
			continue
		}
		if err == nil {
			total, err = total.Add(converted)
		}
		if err != nil {
			return total, nil, err
		}
	}
	return total, missing, nil
}

func noRate(err error) bool {
	return errors.Is(err, currency.ErrUnknownRate) || errors.Is(err, currency.ErrInvalidRate)
}

// lacking is how much more is wanted than there is, and never below zero.
func lacking(want, have money.Money) (money.Money, error) {
	left, err := want.Sub(have)
	if err != nil || left.IsNegative() {
		return money.Zero(want.Currency), err
	}
	return left, nil
}
