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
	// Needs is what is still to be set aside this month. It is zero for a goal that does not ask now.
	Needs money.Money
	// DebtID is the debt that the goal pays off. DebtAPR is its yearly interest rate in percent when
	// known and positive, and DebtLater the rates that take over from it, by month from this one on. DebtBalance is what is currently owed on that debt in the goal's currency
	// (never below zero), used so partial payoff goals charge interest on the full remaining debt.
	// Bills is what the bills for it bring in each month after
	// this one, and Due what they and transfers that were decided on still bring this month. Others is what
	// the goals for the same debt that come before this one ask for in a month. All of it is part of Part, and
	// nobody has to find it again. Empty and zero for a goal that pays off no debt. Of does not know them; see
	// safespend.Household.Saving.
	DebtID      string
	DebtAPR     float64
	DebtLater   []DebtRate
	DebtBalance money.Money
	// Above is by how much the debt is above what it was when the goal began: Have is zero then. ToGo has it. See Owes.
	Above              money.Money
	Bills, Due, Others money.Money
	// Charged is the interest, taxes and insurance that were booked with this month's payments on a loan, and other
	// charges on it, or the interest that the bank of a card charged this month: what was paid is Aside and this. Charge is what the payments that are still to come this month bring
	// of them, which is not owed yet. Taxes is the part for taxes and insurance in every later month, and Ahead what is
	// booked and owed of it already.
	Charged, Charge, Taxes, Ahead money.Money
	// OthersDue is what the goals for the same debt that come before this one still set aside this month.
	// Needs leaves it out already.
	OthersDue money.Money
	// Tried is set when the amount a month is only tried, for a goal that pays off a debt: the most that this month
	// still brings then. See Try.
	Tried *int64
	// Paused is set when it starts again after today, and Wait is in how many months from this one on it asks for
	// nothing: those before the one in which the pause ends. A pause that ends later this month leaves this month's part
	// to come, so Wait is zero then as for a goal that is not paused. The bills for a debt go on in the meantime.
	Paused bool
	Wait   int
}

// Known reports whether the amounts of the goal are known.
func (g Goal) Known() bool { return len(g.Missing) == 0 }

// Reached reports whether the goal has its target.
func (g Goal) Reached() bool { return g.Known() && g.Have.Amount >= g.TargetAmount.Amount }

// Active reports whether the goal asks for money: it is not finished, reached or paused. One whose
// amounts are not known is active, and asks for nothing that could be named.
func (g Goal) Active() bool { return !g.Paused && g.AsksNow() }

// AsksNow reports whether the goal asks for money in this month: it is active, or its pause ends in it.
func (g Goal) AsksNow() bool { return !g.Archived && g.Wait == 0 && !g.Reached() }

// Usable returns the goal without an amount a month in another currency than its target, which earlier versions could
// save, and without a yearly return below zero, and whether it had neither of them. Everything is worked out without
// them, and the app names the goal on every page, see kernelread/unusable.
func Usable(goal domain.Goal) (domain.Goal, bool) {
	set := goal.MonthlyContribution
	if set.IsPositive() && set.Currency != "" && set.Currency != goal.TargetAmount.Currency {
		goal.MonthlyContribution = money.Money{}
	}
	odd := goal.MonthlyContribution != set || goal.ExpectedReturnBips < 0
	goal.ExpectedReturnBips = max(goal.ExpectedReturnBips, 0)
	return goal, !odd
}

// Of works out a goal about money on a day.
func Of(goal domain.Goal, rates currency.Rates, today time.Time) (Goal, error) {
	goal, _ = Usable(goal)
	code := goal.TargetAmount.Currency
	today = dateutil.CalendarDayUTC(today)
	zero := money.Zero(code)
	g := Goal{Goal: goal, Have: zero, ToGo: zero, Aside: zero, Used: zero, Needs: zero, DebtBalance: zero, Above: zero, Bills: zero, Due: zero, Others: zero, OthersDue: zero, Charged: zero, Charge: zero, Taxes: zero, Ahead: zero,
		Paused: dateutil.CalendarDayUTC(goal.PausedUntil).After(today) && !goal.PausedUntil.IsZero()}
	if g.Paused {
		g.Wait = dateutil.MonthsBetween(today, dateutil.CalendarDayUTC(goal.PausedUntil))
	}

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
	if _, err := rates.Convert(money.New(1, code), rates.Base); currency.NoRate(err) {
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
	if g.Wait > 0 {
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
	if err = g.asks(wanting, today); err != nil || g.Part == nil || !g.AsksNow() {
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

// Goes reports whether something is known to come to the goal each month: its Part, or the bills for its
// debt, which pay that off also when nobody has said what the goal gets.
func (g Goal) Goes() bool { return g.Part != nil || g.Bills.IsPositive() }

// Takes is the amount of Part, and zero without one.
func (g Goal) Takes() int64 {
	if g.Part == nil {
		return 0
	}
	return g.Part.Amount
}

// Own is what of an amount a month is left to find for the goal after Bills and Others.
func (g Goal) Own(monthly money.Money) money.Money {
	monthly.Amount = StillAsks(StillAsks(monthly.Amount, g.Bills.Amount), g.Others.Amount)
	return monthly
}

// Asks is what the goal takes of what is left in a month: its Part after Bills and Others, and nil without a part.
func (g Goal) Asks() *money.Money { return g.own(g.Part) }

// Next is Asks for the months after this one, in which its part is Later when there is one.
func (g Goal) Next() *money.Money {
	if g.Later != nil {
		return g.own(g.Later)
	}
	return g.Asks()
}

func (g Goal) own(monthly *money.Money) *money.Money {
	if monthly == nil {
		return nil
	}
	own := g.Own(*monthly)
	return &own
}

// Saver returns the goal as it goes on from this month with an amount a month, in its currency. What
// Bills and Due bring is part of that amount, and comes also when it is more. A paused one starts with the
// month in which the pause ends, but one that pays off a debt starts now, and only gets nothing of its own
// before that month. With its own Part it gets Later in the months after this one.
func (g Goal) Saver(monthly int64) (Saver, error) {
	growth, err := goalinterest.Return(g.ExpectedReturnBips)
	if err != nil {
		return Saver{}, err
	}
	first := monthly
	if g.Wait == 0 {
		// What was set aside this month is part of the first amount already.
		first = max(monthly-g.Aside.Amount-g.Charged.Amount, 0)
	}
	byDay := g.ByDay != nil && monthly == g.ByDay.Amount && !g.MonthlyContribution.IsPositive()
	if !byDay && g.Tried != nil && g.Bills.IsPositive() && g.Due.IsZero() {
		// This month's scheduled debt payment has already gone out, so more that somebody tries begins with the next one,
		// matching Debt. What the saved plan or the day of the goal asks for is asked this month.
		first = min(first, *g.Tried)
	}
	if g.Later != nil && g.Part != nil && monthly == g.Part.Amount {
		monthly = g.Later.Amount
	}
	// Taxes and insurance take nothing off the debt, so the bills pay that much less of it, and then the goal. What the
	// payments of this month are still charged is owed from the start, and what is booked for later months is theirs.
	own := StillAsks(StillAsks(monthly, g.Bills.Amount), StillAsks(g.Taxes.Amount, g.Bills.Amount))
	more := g.Charge.Amount - g.Ahead.Amount // neither is below zero
	have, err := money.Sub(g.Have.Amount-g.Above.Amount, more)
	if err != nil {
		return Saver{}, err
	}
	owed, err := money.Add(g.DebtBalance.Amount, more)
	if err != nil {
		return Saver{}, err
	}
	saver := Saver{Have: have, Target: g.TargetAmount.Amount, Growth: growth, DebtAPR: g.DebtAPR, DebtLater: g.DebtLater,
		DebtBalance: owed, Due: g.Due.Amount, Bills: StillAsks(g.Bills.Amount, g.Taxes.Amount),
		First: StillAsks(first, g.Due.Amount), Monthly: own}
	if g.DebtID != "" {
		saver.Wait = g.Wait
	}
	return saver, nil
}

// Try returns the goal with an amount a month that is only tried, when before is the goal as it is saved. This month
// brings a debt no more than the saved plan still asks for, so the saved amount tried again ends in the same month.
func (g Goal) Try(before Goal) Goal {
	if g.DebtID == "" {
		return g
	}
	var asks int64
	if before.DebtID == g.DebtID && before.Known() && before.AsksNow() && before.TargetAmount.Currency == g.TargetAmount.Currency {
		asks = before.Needs.Amount + before.OthersDue.Amount // no more than its part
	}
	g.Tried = &asks
	return g
}

// Savers returns the goals that share what is left in a month, in their order, and how each goes on with
// its Part. One that pays off a debt is among them without a part too, for others can pay it. Of goals for
// the same debt a later one has what the ones before it get, converted with rates when currencies differ (#855).
func Savers(goals []Goal, rates currency.Rates) (going []Goal, savers []Saver, err error) {
	return saversOf(goals, rates, Goal.Active)
}

func saversOf(goals []Goal, rates currency.Rates, counts func(Goal) bool) (going []Goal, savers []Saver, err error) {
	for _, g := range goals {
		if !counts(g) || !g.Known() || g.Part == nil && g.DebtID == "" {
			continue
		}
		saver, err := g.Saver(g.Takes())
		if err != nil {
			return nil, nil, err
		}
		mixed := false
		for i, before := range going {
			if g.DebtID != "" && before.DebtID == g.DebtID {
				saver.With = append(saver.With, i)
				mixed = mixed || before.TargetAmount.Currency != g.TargetAmount.Currency
			}
		}
		if mixed {
			to := g.TargetAmount.Currency
			saver.Convert = func(from int, amount int64) (int64, error) {
				converted, err := rates.Convert(money.New(amount, going[from].TargetAmount.Currency), to)
				return converted.Amount, err
			}
		}
		going, savers = append(going, g), append(savers, saver)
	}
	return going, savers, nil
}

// StartsOn is the first day of the month from which the goal gets something: this one, or the one
// in which its pause ends. The bills for a debt do not wait for that.
func (g Goal) StartsOn(today time.Time) time.Time {
	if g.Paused && g.DebtID == "" {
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
	m := money.New(min(set.Amount, missing.Amount), missing.Currency)
	return &m, byDay, nil
}

// PartFrom returns the part a goal had in the month of a day when it had an amount then. It is nil
// for a goal without a part.
func PartFrom(goal domain.Goal, had money.Money, day time.Time) (*money.Money, error) {
	goal, _ = Usable(goal)
	missing, err := lacking(goal.TargetAmount, had)
	if err != nil {
		return nil, err
	}
	monthly, _, err := part(goal, missing, day)
	return monthly, err
}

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
	for _, h := range goal.ContributionHistory { // Earlier versions added up entries of a month that was not over.
		if month, err := time.Parse("2006-01", h.Month); err == nil && !month.Before(first) {
			aside = append(aside, h.Amount)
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
		if currency.NoRate(err) {
			if _, err := rates.Convert(money.New(1, c), rates.Base); currency.NoRate(err) {
				missing = append(missing, c)
			}
			if _, err := rates.Convert(money.New(1, code), rates.Base); currency.NoRate(err) {
				missing = append(missing, code)
			}
			continue
		}
		if err == nil {
			total, err = total.Add(converted)
		}
		if err != nil {
			return total, nil, err
		}
	}
	slices.Sort(missing)
	missing = slices.Compact(missing)
	return total, missing, nil
}

// lacking is how much more is wanted than there is, and never below zero.
func lacking(want, have money.Money) (money.Money, error) {
	left, err := want.Sub(have)
	if err != nil || left.IsNegative() {
		return money.Zero(want.Currency), err
	}
	return left, nil
}
