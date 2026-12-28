// SPDX-License-Identifier: MIT

package planning

import (
	"cmp"
	"context"
	"errors"
	"slices"
	"time"

	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/forecast"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernelread/saving"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/planning"
)

func (s service) Plan(ctx context.Context, planID string) (Plan, error) {
	return ask(ctx, s, func(b saving.Book, r kernel.Reader) (Plan, error) {
		stored, err := kernel.Require(r, kernel.Plans, planID)
		if err != nil {
			return Plan{}, err
		}
		o, err := outlookOf(b)
		if err != nil {
			return Plan{}, err
		}
		out, err := o.plan(stored)
		if err != nil {
			return Plan{}, err
		}
		out.CanEdit = s.k.Allows(kernel.EditRecords)
		out.Stamp, err = kernel.StampOf(r, kernel.Plans, planID)
		return out, err
	})
}

// plan works out one plan. One that cannot be worked with has the state PlanUnknown and not an error,
// so that it does not take the others away.
func (o outlook) plan(p domain.Plan) (Plan, error) {
	out, err := o.project(p)
	if unusable(err) {
		return Plan{PlanRow: PlanRow{ID: p.ID, Name: p.Name, State: PlanUnknown}, Today: o.Today, Undated: p.From.IsZero(), Household: p.Household}, nil
	}
	return out, err
}

// unusable reports an error that comes from the figures of a plan and not from reading.
func unusable(err error) bool {
	return errors.Is(err, planning.ErrInvalidAssumption) || errors.Is(err, forecast.ErrProjectionBounds) ||
		errors.Is(err, money.ErrOverflow) || errors.Is(err, money.ErrInvalidRate)
}

// firstMonth is the month a plan begins in, which is this one for a plan that does not say.
func firstMonth(p domain.Plan, today time.Time) time.Time {
	if p.From.IsZero() {
		return dateutil.MonthStart(today)
	}
	return dateutil.MonthStart(p.From)
}

func (o outlook) project(p domain.Plan) (Plan, error) {
	first := firstMonth(p, o.Today)
	out := Plan{PlanRow: PlanRow{ID: p.ID, Name: p.Name, State: PlanLasts}, Today: o.Today, Household: p.Household, Undated: p.From.IsZero()}
	var err error
	if p.Household {
		err = o.household(&out, p, first)
	} else {
		out.Start = DayAmount{Day: first, Amount: o.base(p.StartBalance)}
		var balances []int64
		balances, err = planning.ProjectChecked(p)
		out.Days = o.monthly(first, balances)
	}
	if err != nil {
		return out, err
	}
	out.End = out.Start
	if n := len(out.Days); n > 0 {
		out.End = out.Days[n-1]
	}
	if at := slices.IndexFunc(out.Days, func(d DayAmount) bool { return d.Amount.IsNegative() }); at >= 0 {
		out.State, out.RunsOut = PlanDips, dateutil.MonthStart(out.Days[at].Day)
	}
	if out.End.Amount.IsNegative() {
		short, err := out.End.Amount.NegChecked()
		if err != nil {
			return out, err
		}
		out.State, out.Short = PlanShort, &short
	}
	if n := len(out.Usual); n > 0 && len(out.Days) == n {
		if out.Compared, err = compare(out.End.Amount, out.Usual[n-1].Amount); err != nil {
			return out, err
		}
	}
	return out, o.assumptions(&out, p, first)
}

// household lays a plan over what the household has and usually keeps. The months that are over are as
// they were.
func (o outlook) household(out *Plan, p domain.Plan, first time.Time) error {
	out.Missing = o.now.Missing
	usual, over := []int64(nil), dateutil.MonthsBetween(first, o.Today)
	if o.pace != nil {
		usual, out.Missing = []int64{o.pace.Kept.Amount}, together(out.Missing, o.pace.Missing)
	}
	past := min(max(over, 0), max(p.HorizonMonths, 0))
	days := []time.Time{first.AddDate(0, 0, -1)}
	for i := range past {
		days = append(days, monthEnd(first, i))
	}
	was, missing, err := o.worth(days)
	if err != nil {
		return err
	}
	if over > 0 {
		out.Missing = together(out.Missing, missing)
	}
	// Before a later first month there are only usual months.
	lead := make([][]int64, max(-over-1, 0))
	for i := range lead {
		lead[i] = usual
	}
	before, err := planning.Balances(o.now.Amount.Amount, lead, 0)
	if err != nil {
		return err
	}
	start := o.now.Amount.Amount
	if len(before) > 0 {
		start = before[len(before)-1]
	}
	out.Start = DayAmount{Day: first, Amount: o.base(start)}
	if over > 0 {
		out.Start.Amount = was[0]
	}
	for i, amount := range was[1:] {
		out.Days = append(out.Days, DayAmount{Day: days[i+1], Amount: amount})
	}
	out.Usual = slices.Clone(out.Days)

	moves, err := planning.Moves(o.ahead(p, over))
	if err != nil {
		return err
	}
	moves = moves[past:]
	without := make([][]int64, len(moves))
	for i := range moves {
		if past+i != over {
			moves[i], without[i] = append(moves[i], usual...), usual
		}
	}
	later := dateutil.AddMonths(first, past)
	balances, err := planning.Balances(start, moves, p.AnnualReturnPct)
	if err != nil {
		return err
	}
	out.Days = append(out.Days, o.monthly(later, balances)...)
	if o.pace == nil {
		out.Usual = nil
		return nil
	}
	if balances, err = planning.Balances(start, without, 0); err != nil {
		return err
	}
	out.Usual = append(out.Usual, o.monthly(later, balances)...)
	return nil
}

// ahead leaves out what happened once this month already, because net worth has it.
func (o outlook) ahead(p domain.Plan, over int) domain.Plan {
	p.Items = slices.DeleteFunc(slices.Clone(p.Items), func(item domain.PlanItem) bool {
		return item.Kind == domain.PlanItemOneTime && item.Month == over+1 && !item.Day.IsZero() && !item.Day.After(o.Today)
	})
	return p
}

func compare(end, usual money.Money) (*Compared, error) {
	by, err := end.Sub(usual)
	if err != nil {
		return nil, err
	}
	out := &Compared{Way: Same}
	switch {
	case by.IsPositive():
		out.Way = More
	case by.IsNegative():
		out.Way = Less
	}
	out.By, err = by.AbsChecked()
	return out, err
}

// assumptions writes down what the plan rests on.
func (o outlook) assumptions(out *Plan, p domain.Plan, first time.Time) error {
	monthly, err := planning.MonthlyNetChecked(p)
	if err != nil {
		return err
	}
	out.Monthly = o.base(monthly)
	for _, item := range p.Items {
		if item.Kind == domain.PlanItemOneTime {
			out.Once = append(out.Once, PlanMove{ID: item.ID, Name: item.Label, Day: dayOf(item, first), Amount: o.base(item.Amount)})
		} else if out.Growth == 0 {
			if out.Growth, err = hundredths(item.AnnualGrowthPct); err != nil {
				return err
			}
		}
	}
	slices.SortStableFunc(out.Once, func(x, y PlanMove) int { return cmp.Or(x.Day.Compare(y.Day), cmp.Compare(x.Name, y.Name)) })
	out.Return, err = hundredths(p.AnnualReturnPct)
	return err
}

// dayOf is the day of a single amount. Plans of older versions only know its month, whose first day it
// is then.
func dayOf(item domain.PlanItem, first time.Time) time.Time {
	if !item.Day.IsZero() {
		return dateutil.CalendarDayUTC(item.Day)
	}
	return dateutil.AddMonths(first, max(item.Month, 1)-1)
}
