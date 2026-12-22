// SPDX-License-Identifier: MIT

package planning

import (
	"cmp"
	"context"
	"slices"

	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernelread/dues"
	"github.com/monstercameron/CashFlux/internal/kernelread/saving"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/planning"
)

// mostMoves is how many of the largest amounts Cash lists.
const mostMoves = 5

func (s service) Cash(ctx context.Context, days int) (Cash, error) {
	if days != 30 && days != 90 {
		days = 60
	}
	return ask(ctx, s, func(b saving.Book, _ kernel.Reader) (Cash, error) {
		return cash(b, days, s.k.Allows(kernel.EditRecords))
	})
}

func cash(b saving.Book, days int, canEdit bool) (Cash, error) {
	out := Cash{Today: b.Today, CanEdit: canEdit, State: CashNoAccount}
	f, err := b.Forecast(b.Today.AddDate(0, 0, days))
	if err != nil {
		return out, err
	}
	out.Missing = together(f.Start.Missing, f.Overdrawn.Missing)
	if !slices.ContainsFunc(b.CashAccounts(), func(a domain.Account) bool { return b.Rates.Has(a.Currency) }) {
		return out, nil
	}
	start, err := f.Start.Amount.Sub(f.Overdrawn.Amount)
	if err != nil {
		return out, err
	}
	out.To, out.Start, out.State = f.To, kernel.Total{Amount: start, Missing: out.Missing}, CashNothingDue
	if b.Keep.IsPositive() {
		out.Keep = &b.Keep
	}
	if out.Everyday, err = b.Everyday(); err != nil {
		return out, err
	}
	out.Missing = together(out.Missing, f.In.Missing, f.Out.Missing, b.Month.Missing)
	if len(f.Events) == 0 {
		return out, nil
	}
	out.In, out.Out, out.End = f.In, f.Out, f.End
	for _, day := range f.Days {
		out.Days = append(out.Days, DayAmount(day))
	}
	out.Low, out.Tonight = DayAmount(f.Low), out.Days[0].Amount
	if out.DueToday, err = out.Tonight.Sub(start); err != nil {
		return out, err
	}
	out.Largest = largest(f.Events, b)
	if err := out.trouble(b.Keep.Amount); err != nil {
		return out, err
	}
	return out, out.payday(b, days)
}

// trouble finds the first day that is short.
func (c *Cash) trouble(keep int64) error {
	c.State = CashLasts
	for _, day := range c.Days {
		if day.Amount.IsNegative() {
			missing, err := day.Amount.NegChecked()
			c.State, c.Trouble = CashRunsOut, DayAmount{Day: day.Day, Amount: missing}
			return err
		}
		if c.State == CashLasts && day.Amount.Amount < keep {
			c.State, c.Trouble = CashBelowKeep, day
		}
	}
	return nil
}

func largest(events []dues.Due, b saving.Book) []CashMove {
	counted := slices.DeleteFunc(slices.Clone(events), func(d dues.Due) bool { return d.Value == nil || d.Value.IsZero() })
	size := func(d dues.Due) uint64 {
		if d.Value.IsNegative() {
			return uint64(-(d.Value.Amount + 1)) + 1 // #nosec G115 -- works for the lowest amount as well
		}
		return uint64(d.Value.Amount) // #nosec G115 -- it is not negative
	}
	slices.SortStableFunc(counted, func(x, y dues.Due) int { return cmp.Compare(size(y), size(x)) })
	var out []CashMove
	for _, d := range counted[:min(len(counted), mostMoves)] {
		move := CashMove{ItemID: cmp.Or(d.ItemID, d.BillID), Name: d.Name, Day: d.Day, Overdue: d.Day.Before(b.Today), Amount: *d.Value}
		if d.State == dues.Entered {
			move.ItemID, move.TransactionID = "", d.TransactionID
		}
		out = append(out, move)
	}
	return out
}

// payday says what there is on the evening before the next income, and what can be spent until then.
func (c *Cash) payday(b saving.Book, days int) error {
	day, err := b.Payday(days)
	if err != nil || day.IsZero() {
		return err
	}
	before := c.Days[0]
	for _, d := range c.Days {
		if d.Day.Before(day) {
			before = d
		}
	}
	c.Payday = &DayAmount{Day: day, Amount: before.Amount}
	c.Daily, err = c.daily(b, dateutil.DaysBetween(b.Today, day))
	return err
}

// daily says what can be spent on each of some days so that no day until To ends short.
func (c *Cash) daily(b saving.Book, days int) (*Daily, error) {
	free, err := b.ToSpend(saving.View{})
	if err != nil {
		return nil, err
	}
	c.Missing = together(c.Missing, free.Aside.Missing, free.Goals.Missing, free.Planned.Missing)
	out := &Daily{State: DailyFree, Amount: money.Zero(b.Rates.Base), Goals: free.Aside.Amount}
	for _, more := range []money.Money{free.Goals.Amount, free.Planned.Amount} {
		if out.Goals, err = out.Goals.Add(more); err != nil {
			return nil, err
		}
	}
	if c.State != CashLasts {
		return out, out.short(c, b.Keep)
	}
	stays, err := out.Goals.Add(b.Keep)
	if err != nil {
		return nil, err
	}
	ends := make([]int64, len(c.Days))
	for i, day := range c.Days {
		ends[i] = day.Amount.Amount
	}
	if out.Amount.Amount, err = planning.Daily(ends, stays.Amount, days); err != nil {
		return nil, err
	}
	for i, end := range ends {
		if (end-stays.Amount)/int64(min(i+1, days)) <= out.Amount.Amount {
			out.Day = c.Days[i].Day
			break
		}
	}
	switch {
	case out.Amount.IsPositive():
	case out.Goals.IsPositive():
		out.State = DailyGoals
	default:
		out.State = DailyNone
	}
	return out, nil
}

// short says how much is missing on the day of Trouble.
func (d *Daily) short(c *Cash, keep money.Money) error {
	d.State, d.Day = DailyShort, c.Trouble.Day
	at := slices.IndexFunc(c.Days, func(day DayAmount) bool { return day.Day.Equal(d.Day) })
	missing, err := keep.Sub(c.Days[at].Amount)
	d.Short = &missing
	return err
}
