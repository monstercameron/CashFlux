// SPDX-License-Identifier: MIT

package recurring

import (
	"context"
	"slices"
	"time"

	"github.com/monstercameron/CashFlux/internal/bills"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernelread/dues"
)

func (s service) Moves(ctx context.Context, billID string, due time.Time) ([]Moved, error) {
	return kernel.Query(ctx, s.k, func(r kernel.Reader) ([]Moved, error) {
		b, err := s.read(r)
		if err != nil {
			return nil, err
		}
		until, err := b.CycleEnd()
		if err != nil {
			return nil, err
		}
		f, err := b.Forecast(until)
		if err != nil {
			return nil, err
		}
		due = dateutil.CalendarDayUTC(due)
		is := func(d dues.Due) bool {
			return billID != "" && d.BillID == billID && (d.Day.Equal(due) || d.Named().Equal(due))
		}
		at := slices.IndexFunc(f.Events, is)
		if at < 0 {
			if slices.ContainsFunc(f.OutsideCash, is) {
				return nil, nil
			}
			return nil, problem("due", ProblemNotDue, b.billName(billID), due)
		}
		if !f.Known || len(f.Start.Missing)+len(f.Overdrawn.Missing) > 0 {
			return nil, nil
		}
		var stopDay time.Time
		if stop := slices.IndexFunc(f.Events, func(d dues.Due) bool { return d.Value == nil }); stop >= 0 {
			stopDay = f.Events[stop].Day
			if !f.Events[at].Day.Before(stopDay) {
				return nil, nil
			}
			if last := stopDay.AddDate(0, 0, -1); last.Before(until) {
				until = last
			}
			if until.Before(b.Today) {
				return nil, nil
			}
		}
		var out []Moved
		for day := b.Today; !day.After(until); day = day.AddDate(0, 0, 1) {
			moved, err := b.moved(f, at, day, stopDay)
			if err != nil {
				return nil, err
			}
			out = append(out, moved)
		}
		return out, nil
	})
}

func (b records) moved(f dues.Forecast, at int, day, stopDay time.Time) (Moved, error) {
	then, err := b.Moving(f, at, day)
	if err != nil {
		return Moved{}, err
	}
	baseLow, thenLow := f.Low, then.Low
	if !stopDay.IsZero() {
		if low, ok := lowestBefore(f.Days, stopDay); ok {
			baseLow = low
		}
		if low, ok := lowestBefore(then.Days, stopDay); ok {
			thenLow = low
		}
		then.Days = slices.DeleteFunc(slices.Clone(then.Days), func(d Balance) bool { return !d.Day.Before(stopDay) })
		then.Low = thenLow
		then.Tight = dues.TightnessOf(then.Start.Amount.Amount-then.Overdrawn.Amount.Amount, thenLow.Amount.Amount, b.Keep.Amount)
	}
	opening, err := b.opening(then)
	if err != nil {
		return Moved{}, err
	}
	gain, err := thenLow.Amount.Sub(baseLow.Amount)
	return Moved{Day: day, Days: then.Days, Low: thenLow, Case: opening.Case, Gain: gain}, err
}

func lowestBefore(days []Balance, stopDay time.Time) (Balance, bool) {
	var low Balance
	found := false
	for _, d := range days {
		if !d.Day.Before(stopDay) {
			break
		}
		if !found || d.Amount.Amount < low.Amount.Amount {
			low, found = d, true
		}
	}
	return low, found
}

// billName is what a bill is called, empty when it is gone.
func (b records) billName(id string) string {
	if item, ok := bills.RecurringIDFromAccount(id); ok {
		id = item
	}
	if item, ok := b.Item(id); ok {
		return item.Label
	}
	account, _ := b.Account(id)
	return account.Name
}
