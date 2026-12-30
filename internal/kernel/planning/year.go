// SPDX-License-Identifier: MIT

package planning

import (
	"cmp"
	"context"
	"slices"
	"strings"
	"time"

	"github.com/monstercameron/CashFlux/internal/balancesheet"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/inflation"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernelread/saving"
	"github.com/monstercameron/CashFlux/internal/ledger"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/planning"
)

const yearMonths = 12

// outlook is what estimates of net worth start from.
type outlook struct {
	saving.Book
	// counted are the accounts that net worth adds up.
	counted []domain.Account
	now     kernel.Total
	pace    *Pace
}

func outlookOf(b saving.Book) (outlook, error) {
	out := outlook{Book: b}
	out.counted = ledger.Convertible(b.Accounts, b.Rates)
	worth, missing, err := out.worth([]time.Time{b.Today})
	if err != nil {
		return out, err
	}
	out.now = kernel.Total{Amount: worth[0], Missing: missing}
	out.pace, err = worthPace(b)
	return out, err
}

func (o outlook) base(amount int64) money.Money { return money.New(amount, o.Rates.Base) }

// worth returns net worth at the end of some days, and the currencies without a rate in which there was
// money on one of them.
func (o outlook) worth(days []time.Time) ([]money.Money, []string, error) {
	cutoffs := make([]time.Time, len(days))
	for i, day := range days {
		cutoffs[i] = day.AddDate(0, 0, 1)
	}
	points, err := balancesheet.Series(o.counted, o.Transactions, cutoffs, o.Rates)
	if err != nil {
		return nil, nil, err
	}
	missing, err := balancesheet.MissingOver(o.Accounts, o.Transactions, cutoffs, o.Rates)
	if err != nil {
		return nil, nil, err
	}
	out := make([]money.Money, len(points))
	for i, point := range points {
		out[i] = o.base(point.NetMinor)
	}
	return out, missing.Net, nil
}

func (s service) Year(ctx context.Context, less string) (Year, error) {
	return ask(ctx, s, func(b saving.Book, r kernel.Reader) (Year, error) {
		o, err := outlookOf(b)
		if err != nil {
			return Year{}, err
		}
		plans, err := kernel.List(r, kernel.Plans)
		if err != nil {
			return Year{}, err
		}
		prices, err := readInflation(r)
		if err != nil {
			return Year{}, err
		}
		out := Year{Today: b.Today, CanEdit: s.k.Allows(kernel.EditRecords), State: YearNoAccount, Now: o.now, Missing: o.now.Missing}
		if out.Inflation, err = hundredths(prices); err != nil {
			return out, err
		}
		if out.Plans, err = o.rows(plans); err != nil || len(o.counted) == 0 {
			return out, err
		}
		var missing []string
		if out.Past, missing, err = o.past(); err != nil {
			return out, err
		}
		out.Missing = together(out.Missing, missing)
		if o.pace == nil {
			out.State, out.Ready = YearNoPace, ready(b)
			return out, nil
		}
		out.Pace, out.Missing = o.pace, together(out.Missing, o.pace.Missing)
		lessAmount := tried(less, b.Rates)
		if lessAmount != nil && lessAmount.ExceedsMax() {
			return out, tooLarge("less", money.ErrOverflow)
		}
		return out, tooLarge("less", o.year(&out, lessAmount, prices))
	})
}

// year goes on with the usual month, and once more with less spending.
func (o outlook) year(out *Year, less *money.Money, prices float64) error { // float: a percentage, read exactly
	var err error
	if out.Usual, err = o.pacing(o.now.Amount.Amount, o.pace.Kept.Amount); err != nil {
		return err
	}
	out.End = out.Usual[yearMonths-1]
	change, err := out.End.Amount.Sub(o.now.Amount)
	if err != nil {
		return err
	}
	if out.Change, err = change.AbsChecked(); err != nil {
		return err
	}
	below := slices.IndexFunc(out.Usual, func(d DayAmount) bool { return d.Amount.IsNegative() })
	switch {
	case below >= 0 && !o.now.Amount.IsNegative():
		out.State, out.BelowFrom = YearBelowZero, dateutil.MonthStart(out.Usual[below].Day)
	case change.IsPositive():
		out.State = YearUp
	case change.IsNegative():
		out.State = YearDown
	default:
		out.State = YearSame
	}
	last := out.End.Amount
	if less != nil && o.Month.Spending.IsPositive() {
		if out.Tried, err = o.trying(*less, out.End.Amount); err != nil {
			return err
		}
		last = out.Tried.End.Amount
	}
	if prices <= 0 {
		return nil
	}
	real, err := inflation.InToday(last.Amount, prices, yearMonths)
	if err != nil {
		return err
	}
	amount := o.base(real)
	out.Real = &amount
	return nil
}

func (o outlook) trying(less, usual money.Money) (*Tried, error) {
	out := &Tried{Less: less}
	if spending := o.Month.Spending; less.Amount > spending.Amount {
		out.Less, out.Most = spending, &spending
	}
	kept, err := o.pace.Kept.Add(out.Less)
	if err != nil {
		return nil, err
	}
	if out.Days, err = o.pacing(o.now.Amount.Amount, kept.Amount); err != nil {
		return nil, err
	}
	out.End = out.Days[yearMonths-1]
	out.More, err = out.End.Amount.Sub(usual)
	return out, err
}

// pacing adds the same amount in each of the twelve months after this one.
func (o outlook) pacing(start, monthly int64) ([]DayAmount, error) {
	moves := make([][]int64, yearMonths)
	for i := range moves {
		moves[i] = []int64{monthly}
	}
	balances, err := planning.Balances(start, moves, 0)
	if err != nil {
		return nil, err
	}
	return o.monthly(dateutil.AddMonths(dateutil.MonthStart(o.Today), 1), balances), nil
}

// monthly puts balances at the ends of the months from one on.
func (o outlook) monthly(first time.Time, balances []int64) []DayAmount {
	out := make([]DayAmount, len(balances))
	for i, balance := range balances {
		out[i] = DayAmount{Day: monthEnd(first, i), Amount: o.base(balance)}
	}
	return out
}

// past is net worth at the end of the last twelve months, and today, with the currencies that it misses.
func (o outlook) past() ([]DayAmount, []string, error) {
	first, recorded := ledger.FirstDay(o.counted, o.Transactions)
	var days []time.Time
	for i := -yearMonths; i < 0; i++ {
		if day := monthEnd(o.Today, i); recorded && !day.Before(first) {
			days = append(days, day)
		}
	}
	days = append(days, o.Today)
	amounts, missing, err := o.worth(days)
	if err != nil {
		return nil, nil, err
	}
	out := make([]DayAmount, len(days))
	for i, day := range days {
		out[i] = DayAmount{Day: day, Amount: amounts[i]}
	}
	return out, missing, nil
}

// rows are the plans that run out soonest first, then unknown ones, then the rest by name.
func (o outlook) rows(plans []domain.Plan) ([]PlanRow, error) {
	var out []PlanRow
	for _, p := range plans {
		plan, err := o.plan(p)
		if err != nil {
			return nil, err
		}
		out = append(out, plan.PlanRow)
	}
	rank := func(r PlanRow) int {
		switch {
		case !r.RunsOut.IsZero():
			return 0
		case r.State == PlanUnknown:
			return 1
		default:
			return 2
		}
	}
	slices.SortFunc(out, func(x, y PlanRow) int {
		if c := cmp.Compare(rank(x), rank(y)); c != 0 {
			return c
		}
		if !x.RunsOut.IsZero() {
			if c := x.RunsOut.Compare(y.RunsOut); c != 0 {
				return c
			}
		}
		return cmp.Or(cmp.Compare(strings.ToLower(x.Name), strings.ToLower(y.Name)), cmp.Compare(x.ID, y.ID))
	})
	return out, nil
}
