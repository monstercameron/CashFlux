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
)

// mostMoves is how many of the largest amounts Cash lists.
const mostMoves = 5

func (s service) Cash(ctx context.Context, days int) (Cash, error) {
	if days != 30 && days != 90 {
		days = saving.DaysAhead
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
	if err := out.trouble(b.Trouble(f)); err != nil {
		return out, err
	}
	return out, out.payday(b, f)
}

// trouble says what is wrong with a day, if there is one.
func (c *Cash) trouble(at int) (err error) {
	c.State = CashLasts
	if at < 0 {
		return nil
	}
	c.State, c.Trouble = CashBelowKeep, c.Days[at]
	if c.Trouble.Amount.IsNegative() {
		c.State = CashRunsOut
		c.Trouble.Amount, err = c.Trouble.Amount.NegChecked()
	}
	return err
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
func (c *Cash) payday(b saving.Book, f dues.Forecast) error {
	day, err := b.Payday(dateutil.DaysBetween(b.Today, f.To))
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
	if c.Daily, err = b.Daily(f); err == nil && c.Daily != nil {
		c.Missing = together(c.Missing, c.Daily.Missing)
	}
	return err
}
