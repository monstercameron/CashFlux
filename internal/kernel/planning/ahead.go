// SPDX-License-Identifier: MIT

package planning

import (
	"slices"
	"time"

	"github.com/monstercameron/CashFlux/internal/kernelread/dues"
	"github.com/monstercameron/CashFlux/internal/kernelread/saving"
	"github.com/monstercameron/CashFlux/internal/money"
)

// Ahead is the cash of the next 60 days with a purchase that is paid today, and without it. Like Cash it
// counts what is due and no everyday spending.
type Ahead struct {
	// Start is what there is now.
	Start money.Money
	// Days are the ends of the days without the purchase, and After those with it.
	Days, After []DayAmount
	// Moves are what is due in those days, in the order in which it counts, as in Cash.Moves. The purchase
	// is not one of them.
	Moves []CashMove
	// Low is the first of the days of After with the lowest amount.
	Low DayAmount
	// Touches is what the purchase takes the money from, nil when no day falls short of anything. In
	// the state PurchaseFits it is about a later day: Free leaves alone what this month asks for, and
	// nothing that is due after it.
	Touches *Touched
}

// Touched is what goes short on a day because of a purchase. When several do, it is the first of the
// kinds in the order below.
type Touched struct {
	Kind TouchedKind
	// Name is that of the largest payment due on Day, for TouchedBill, and that of the goal for
	// TouchedGoal when a single one has money there or asks for it. It is empty otherwise.
	Name string
	// Day is the first day on which it goes short, and Short what is missing on it, above zero.
	Day   time.Time
	Short money.Money
	// Already says that a day goes short of the same without the purchase too.
	Already bool
}

// TouchedKind says what goes short.
type TouchedKind string

const (
	// TouchedCash means that there is not as much money today as the price.
	TouchedCash TouchedKind = "cash"
	// TouchedBill means that a day ends below zero, so that a payment cannot be made.
	TouchedBill TouchedKind = "bill"
	// TouchedGoal means that a day ends with less than Daily.Goals, the money for goals.
	TouchedGoal TouchedKind = "goal"
	// TouchedKeep means that a day ends with less than the money for goals and the amount to keep.
	TouchedKeep TouchedKind = "keep"
)

// ahead draws the days with and without the purchase.
func (p *Purchase) ahead(b saving.Book, free saving.ToSpend) error {
	f, err := b.Forecast(b.Today.AddDate(0, 0, saving.DaysAhead))
	if err != nil {
		return err
	}
	out := Ahead{Moves: moves(f.Events, b)}
	if out.Start, err = f.Start.Amount.Sub(f.Overdrawn.Amount); err != nil {
		return err
	}
	for i, day := range f.Days {
		left, err := day.Amount.Sub(*p.Price)
		if err != nil {
			return err
		}
		out.Days, out.After = append(out.Days, DayAmount(day)), append(out.After, DayAmount{Day: day.Day, Amount: left})
		if i == 0 || left.Amount < out.Low.Amount.Amount {
			out.Low = out.After[i]
		}
	}
	p.Missing = together(p.Missing, f.Start.Missing, f.Overdrawn.Missing, f.In.Missing, f.Out.Missing)
	if out.Touches, err = out.touched(b, f, free, *p.Price); err != nil {
		return err
	}
	p.Ahead = &out
	return nil
}

// touched finds what the purchase takes the money from.
func (a *Ahead) touched(b saving.Book, f dues.Forecast, free saving.ToSpend, price money.Money) (*Touched, error) {
	if lacks, err := price.Sub(a.Start); err != nil || price.IsPositive() && lacks.IsPositive() {
		return &Touched{Kind: TouchedCash, Day: b.Today, Short: lacks, Already: a.Start.IsNegative()}, err
	}
	forGoals := free.Aside.Amount
	for _, more := range []money.Money{free.Goals.Amount, free.Planned.Amount} {
		var err error
		if forGoals, err = forGoals.Add(more); err != nil {
			return nil, err
		}
	}
	all, err := forGoals.Add(b.Keep)
	if err != nil {
		return nil, err
	}
	for _, level := range []struct {
		kind   TouchedKind
		amount money.Money
	}{{TouchedBill, money.Zero(price.Currency)}, {TouchedGoal, forGoals}, {TouchedKeep, all}} {
		below := func(d DayAmount) bool { return d.Amount.Amount < level.amount.Amount }
		at := slices.IndexFunc(a.After, below)
		if at < 0 {
			continue
		}
		out := &Touched{Kind: level.kind, Day: a.After[at].Day, Already: slices.ContainsFunc(a.Days, below)}
		switch level.kind {
		case TouchedBill:
			out.Name = f.Largest(out.Day)
		case TouchedGoal:
			out.Name = onlyGoal(b, free)
		}
		out.Short, err = level.amount.Sub(a.After[at].Amount)
		return out, err
	}
	return nil, nil
}

// onlyGoal is the name of the goal that all the money for goals is for, empty when there are several.
func onlyGoal(b saving.Book, free saving.ToSpend) string {
	if !free.Planned.Amount.IsZero() {
		return "" // It was shared out for something else than goals too.
	}
	holds := map[string]bool{}
	for _, account := range free.Accounts {
		holds[account.ID] = true
	}
	name, count := "", 0
	for _, goal := range b.Goals {
		has := goal.Needs.IsPositive()
		for _, part := range goal.Allocations {
			has = has || holds[part.AccountID] && part.Amount.IsPositive()
		}
		if has {
			name, count = goal.Name, count+1
		}
	}
	if count != 1 {
		return ""
	}
	return name
}
