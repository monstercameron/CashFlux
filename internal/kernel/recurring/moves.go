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
		var out []Moved
		for day := b.Today; !day.After(until); day = day.AddDate(0, 0, 1) {
			moved, err := b.moved(f, at, day)
			if err != nil {
				return nil, err
			}
			out = append(out, moved)
		}
		return out, nil
	})
}

func (b records) moved(f dues.Forecast, at int, day time.Time) (Moved, error) {
	then, err := b.Moving(f, at, day)
	if err != nil {
		return Moved{}, err
	}
	opening, err := b.opening(then)
	if err != nil {
		return Moved{}, err
	}
	gain, err := then.Low.Amount.Sub(f.Low.Amount)
	return Moved{Day: day, Days: then.Days, Low: then.Low, Case: opening.Case, Gain: gain}, err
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
