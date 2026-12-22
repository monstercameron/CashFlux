// SPDX-License-Identifier: MIT

package saving

import (
	"slices"
	"time"

	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/kernelread/dues"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/planning"
)

// DailyState says what holds back spending until the next income.
type DailyState string

const (
	// DailyFree means that something can be spent every day. Amount is above zero.
	DailyFree DailyState = "free"
	// DailyShort means that a day ends below the amount to keep already, or below zero. Day is that day,
	// see Trouble, and Short is what is missing on it to the amount to keep. Amount is zero.
	DailyShort DailyState = "short"
	// DailyGoals means that some day needs all there is once Goals is left alone. Amount is zero.
	DailyGoals DailyState = "goals"
	// DailyNone means that some day leaves nothing above the amount to keep, or less than a cent for
	// every day, though none is short and no goal wants anything. Amount is zero.
	DailyNone DailyState = "none"
)

// Daily is what can be spent every day from today to the day before the next income, besides what is
// due. Whoever does so ends no day of the forecast with less than the amount to keep and Goals
// together, not even those after the next income. CashFlux.Planning.daily_keeps proves it.
type Daily struct {
	State DailyState
	// Amount is rounded down and never below zero.
	Amount money.Money
	// Day is the first day that allows no more than Amount.
	Day time.Time
	// Short is what is missing on Day to the amount to keep. Nil in the other states.
	Short *money.Money
	// Tight says, in the state DailyFree, that Amount is less than what Everyday comes to on a day, so
	// that spending as usual would be too much. It is false without a usual month.
	Tight bool
	// Goals is left alone: what is set aside for goals in the cash, what they still ask for this month,
	// and what was shared out and still has to be transferred. It is never below zero. ToSpend leaves the
	// same out of what can be spent this month.
	Goals money.Money
	// Missing are the currencies that Goals lacks, sorted and without repeats.
	Missing []string
}

// DaysAhead is how many days Home looks ahead for Daily, and Planning as long as nobody asks for another
// number.
const DaysAhead = 60

// Trouble finds the first day of a forecast that ends below zero, or, when none does, the first that
// ends below the amount to keep. It is -1 when no day does either.
func (b Book) Trouble(f dues.Forecast) int {
	if at := slices.IndexFunc(f.Days, func(d dues.Balance) bool { return d.Amount.IsNegative() }); at >= 0 {
		return at
	}
	return slices.IndexFunc(f.Days, func(d dues.Balance) bool { return d.Amount.Amount < b.Keep.Amount })
}

// Daily says what can be spent on each day until the next income so that no day of a forecast ends
// short. It is nil when nothing is due in the forecast, and when no income is.
func (b Book) Daily(f dues.Forecast) (*Daily, error) {
	payday, err := b.Payday(dateutil.DaysBetween(b.Today, f.To))
	if err != nil || payday.IsZero() || len(f.Events) == 0 {
		return nil, err
	}
	free, err := b.ToSpend(View{})
	if err != nil {
		return nil, err
	}
	out := &Daily{State: DailyFree, Amount: money.Zero(b.Rates.Base), Goals: free.Aside.Amount,
		Missing: together(free.Aside.Missing, free.Goals.Missing, free.Planned.Missing)}
	for _, more := range []money.Money{free.Goals.Amount, free.Planned.Amount} {
		if out.Goals, err = out.Goals.Add(more); err != nil {
			return nil, err
		}
	}
	if at := b.Trouble(f); at >= 0 {
		missing, err := b.Keep.Sub(f.Days[at].Amount)
		out.State, out.Day, out.Short = DailyShort, f.Days[at].Day, &missing
		return out, err
	}
	if err := out.most(f, b.Keep, dateutil.DaysBetween(b.Today, payday)); err != nil || out.State != DailyFree {
		return out, err
	}
	usual, err := b.Everyday()
	if err != nil || usual == nil {
		return out, err
	}
	each, err := planning.Share(usual.Amount, 1)
	out.Tight = out.Amount.Amount < each
	return out, err
}

// most works out the amount for each of some days.
func (d *Daily) most(f dues.Forecast, keep money.Money, days int) error {
	stays, err := d.Goals.Add(keep)
	if err != nil {
		return err
	}
	ends := make([]int64, len(f.Days))
	for i, day := range f.Days {
		ends[i] = day.Amount.Amount
	}
	if d.Amount.Amount, err = planning.Daily(ends, stays.Amount, days); err != nil {
		return err
	}
	for i, end := range ends {
		if (end-stays.Amount)/int64(min(i+1, days)) <= d.Amount.Amount {
			d.Day = f.Days[i].Day
			break
		}
	}
	switch {
	case d.Amount.IsPositive():
	case d.Goals.IsPositive():
		d.State = DailyGoals
	default:
		d.State = DailyNone
	}
	return nil
}
