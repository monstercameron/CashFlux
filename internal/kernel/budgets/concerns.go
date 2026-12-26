// SPDX-License-Identifier: MIT

package budgets

import (
	"errors"
	"time"

	"github.com/monstercameron/CashFlux/internal/budgeting"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/money"
)

// ConcernKind says what needs attention.
type ConcernKind string

// What can need attention, the most pressing first.
const (
	// IsOver: Budget is over by Amount with DaysLeft; EndsOver: today is the last day of its
	// period; EndedOver: the period has ended. SeveralOver: Count budgets are over by Amount.
	IsOver      ConcernKind = "over"
	EndsOver    ConcernKind = "over-last"
	EndedOver   ConcernKind = "over-past"
	SeveralOver ConcernKind = "many"
	// BillsShort: Budget needs Amount more for bills that are due by Day.
	BillsShort ConcernKind = "bills"
	// RateMissing: Count budgets have no figures without the exchange rates in Missing.
	RateMissing ConcernKind = "rate"
	// PlanTooBig: the plan gives out Amount more than comes in.
	PlanTooBig ConcernKind = "plan"
	// TooFastNow: Budget will be over by about Amount on Day. It is an estimate.
	TooFastNow ConcernKind = "pace"
	// IncomeLate: Amount of the income the plan counts on has not come in although half of the days
	// are over. Hundredths is the change for AdjustAll that fits the plan to what came in, rounded
	// down; zero when no change can.
	IncomeLate ConcernKind = "income"
	// LeftoverWaits: the month of Day left Amount, and nobody has said where it goes.
	LeftoverWaits ConcernKind = "leftover"
	// FundsShort: the sinking funds need Amount more a month than is left.
	FundsShort ConcernKind = "funds"
)

// concernsShown is how many concerns a page lists.
const concernsShown = 3

// Concern is something to do something about. ConcernKind says which fields it uses.
type Concern struct {
	Kind                        ConcernKind
	BudgetID, Budget            string
	Count, DaysLeft, Hundredths int
	Amount                      money.Money
	Day                         time.Time
	Missing                     []string
}

func (s service) concerns(r kernel.Reader, p picture, page *Page) error {
	about := make(map[ConcernKind][]Concern)
	if page.Pool == nil { // One amount for everything does not look at the budgets or their plan.
		if err := p.planConcerns(r, about, page); err != nil {
			return err
		}
	}
	if page.Phase != Future {
		left, _, err := s.leftover(r, p.member)
		if err != nil && !errors.Is(err, kernel.ErrInvalid) {
			return err // A missing exchange rate is a concern of its own.
		}
		if err == nil && left.Due {
			about[LeftoverWaits] = []Concern{{Amount: left.Found, Day: left.Month}}
		}
	}
	for _, kind := range []ConcernKind{IsOver, EndsOver, EndedOver, SeveralOver, BillsShort, RateMissing, PlanTooBig, TooFastNow, IncomeLate, LeftoverWaits, FundsShort} {
		for _, c := range about[kind] {
			if c.Kind = kind; len(page.Concerns) < concernsShown {
				page.Concerns = append(page.Concerns, c)
			}
		}
	}
	return nil
}

// planConcerns looks at the budgets and at what they come to.
func (p picture) planConcerns(r kernel.Reader, about map[ConcernKind][]Concern, page *Page) error {
	if err := p.budgetConcerns(r, about, page); err != nil {
		return err
	}
	if page.Unassigned != nil && page.Unassigned.IsNegative() && page.Phase != Past {
		about[PlanTooBig] = []Concern{{Amount: page.Unassigned.Abs()}}
	}
	if err := incomeConcern(about, page); err != nil {
		return err
	}
	return fundsConcern(about, page)
}

// budgetConcerns looks at each budget, which are sorted with the worst first.
func (p picture) budgetConcerns(r kernel.Reader, about map[ConcernKind][]Concern, page *Page) error {
	var over []Line
	var unknown Concern
	for _, line := range page.Budgets {
		c := Concern{BudgetID: line.ID, Budget: line.Name, Amount: line.By, DaysLeft: line.DaysLeft, Day: line.To}
		switch line.Standing {
		case OverLimit:
			over = append(over, line)
		case ShortForBills:
			c.Day = time.Time{}
			for _, bill := range line.Bills {
				if !bill.SetAside && bill.Due.After(c.Day) {
					c.Day = bill.Due
				}
			}
			if c.Day.IsZero() {
				c.Day = line.To // Only what is set aside for later is missing.
			}
			about[BillsShort] = append(about[BillsShort], c)
		case HeadingOver:
			about[TooFastNow] = append(about[TooFastNow], c)
		case Unknown:
			unknown.Count++
			unknown.Missing = p.missing(append(unknown.Missing, line.Missing...))
		}
	}
	if len(unknown.Missing) > 0 {
		about[RateMissing] = []Concern{unknown}
	}
	if len(over) == 1 {
		line, kind := over[0], IsOver
		switch {
		case page.Phase == Past && line.Day == 0:
			kind = EndedOver
		case page.Phase == Current && line.DaysLeft == 0:
			kind = EndsOver
		}
		about[kind] = []Concern{{BudgetID: line.ID, Budget: line.Name, Amount: line.By, DaysLeft: line.DaysLeft, Day: line.To}}
	} else if len(over) > 1 {
		var amounts []money.Money
		for _, line := range over {
			amounts = append(amounts, line.By)
		}
		sum, err := p.sum(r, amounts)
		if err != nil {
			return err
		}
		about[SeveralOver] = []Concern{{Count: len(over), Amount: sum.Amount, Missing: sum.Missing}}
	}
	return nil
}

// incomeConcern compares what came in with what the plan counts on, once half of the days are over
// and the plan gives out more than there is.
func incomeConcern(about map[ConcernKind][]Concern, page *Page) error {
	gone := dateutil.DaysBetween(page.From, page.Today) + 1
	if page.Phase != Current || gone*2 < dateutil.DaysBetween(page.From, page.To)+1 || !page.Income.Complete() || !page.Received.Complete() ||
		!page.CarriedIn.Complete() || !page.Planned.Complete() || !page.Saved.Complete() {
		return nil
	}
	late, err := page.Income.Amount.Sub(page.Received.Amount)
	if err != nil || !late.IsPositive() {
		return err
	}
	has, err := page.Received.Amount.Add(page.CarriedIn.Amount)
	if err != nil {
		return err
	}
	forBudgets, err := has.Sub(page.Saved.Amount)
	if err != nil || forBudgets.Amount >= page.Planned.Amount.Amount {
		return err
	}
	c := Concern{Amount: late}
	if forBudgets.IsPositive() {
		change, err := forBudgets.Sub(page.Planned.Amount)
		if err != nil {
			return err
		}
		hundredths, err := money.MulDiv(change.Amount, 10000, page.Planned.Amount.Amount, money.RoundFloor)
		if err != nil {
			return err
		}
		if hundredths >= budgeting.AdjustMinPct*100 {
			c.Hundredths = int(hundredths)
		}
	}
	about[IncomeLate] = []Concern{c}
	return nil
}

// fundsConcern compares what sinking funds ask for with the income that has no job yet.
func fundsConcern(about map[ConcernKind][]Concern, page *Page) error {
	if page.Phase == Past || page.Unassigned == nil || !page.Funds.Amount.IsPositive() {
		return nil
	}
	short := page.Funds.Amount
	if page.Unassigned.IsPositive() {
		var err error
		if short, err = short.Sub(*page.Unassigned); err != nil {
			return err
		}
	}
	if short.IsPositive() {
		about[FundsShort] = []Concern{{Amount: short, Missing: page.Funds.Missing}}
	}
	return nil
}
