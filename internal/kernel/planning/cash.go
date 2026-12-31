// SPDX-License-Identifier: MIT

package planning

import (
	"cmp"
	"context"
	"slices"
	"time"

	"github.com/monstercameron/CashFlux/internal/dateutil"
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
		days = saving.DaysAhead
	}
	return ask(ctx, s, func(b saving.Book, _ kernel.Reader) (Cash, error) {
		return cash(b, days, s.k.Allows(kernel.EditRecords))
	})
}

func cash(b saving.Book, days int, canEdit bool) (Cash, error) {
	out := Cash{Today: b.Today, CanEdit: canEdit, State: CashNoAccount, End: money.Zero(b.Rates.Base)}
	f, err := b.Forecast(b.Today.AddDate(0, 0, days))
	if err != nil {
		return out, err
	}
	out.Missing = together(f.Start.Missing, f.Overdrawn.Missing)
	if !f.Known {
		return out, nil
	}
	start, err := f.Start.Amount.Sub(f.Overdrawn.Amount)
	if err != nil {
		return out, err
	}
	out.Span, out.To, out.Start, out.State = days, f.To, kernel.Total{Amount: start, Missing: out.Missing}, CashNothingDue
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
	if out.Everyday != nil {
		if out.DaysWithEveryday, err = withEveryday(out.Days, *out.Everyday); err != nil {
			return out, err
		}
		left := out.DaysWithEveryday[days].Amount
		out.WithEveryday = &left
	}
	out.Moves = moves(f.Events, b)
	var rest []CashMove
	out.Grouped, rest = largest(out.Moves)
	if out.Others, err = others(rest); err != nil {
		return out, err
	}
	if err := out.trouble(b.Trouble(f)); err != nil {
		return out, err
	}
	if err := out.everydayTrouble(); err != nil {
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

// everydayTrouble finds the lowest day with everyday spending and, when scheduled items alone stay
// at or above zero, the first day everyday spending pushes cash below zero.
func (c *Cash) everydayTrouble() error {
	if len(c.DaysWithEveryday) == 0 {
		return nil
	}
	low := c.DaysWithEveryday[0]
	for _, day := range c.DaysWithEveryday[1:] {
		if day.Amount.Amount < low.Amount.Amount {
			low = day
		}
	}
	c.LowWithEveryday = &low
	if c.State == CashRunsOut {
		return nil
	}
	for _, day := range c.DaysWithEveryday {
		if day.Amount.IsNegative() {
			missing, err := day.Amount.NegChecked()
			if err != nil {
				return err
			}
			c.EverydayRunsOut = &DayAmount{Day: day.Day, Amount: missing}
			return nil
		}
	}
	return nil
}

// withEveryday takes the usual month's everyday spending off the days after the first of them. Each day is
// rounded on its own, so that no difference grows from day to day.
func withEveryday(days []DayAmount, month money.Money) ([]DayAmount, error) {
	out := make([]DayAmount, len(days))
	for i, day := range days {
		spent, err := planning.Share(month.Amount, i)
		if err != nil {
			return nil, err
		}
		left, err := day.Amount.Sub(money.New(spent, month.Currency))
		if err != nil {
			return nil, err
		}
		out[i] = DayAmount{Day: day.Day, Amount: left}
	}
	return out, nil
}

// moves are the events that change the amount, in the order in which they count.
func moves(events []dues.Due, b saving.Book) []CashMove {
	var out []CashMove
	for _, d := range events {
		if d.Value == nil || d.Value.IsZero() {
			continue
		}
		move := CashMove{ItemID: cmp.Or(d.ItemID, d.BillID), Name: d.Name, Day: d.Day, Overdue: d.State == dues.Overdue, Amount: *d.Value}
		if d.State == dues.Entered {
			move.ItemID, move.TransactionID = "", d.TransactionID
		}
		out = append(out, move)
	}
	return out
}

// largest returns the largest amounts, with the same amounts of an item together, and what is in none of
// these groups.
func largest(all []CashMove) (groups []CashGroup, rest []CashMove) {
	size := func(m CashMove) uint64 {
		if m.Amount.IsNegative() {
			return uint64(-(m.Amount.Amount + 1)) + 1 // #nosec G115 -- works for the lowest amount as well
		}
		return uint64(m.Amount.Amount) // #nosec G115 -- it is not negative
	}
	out := slices.Clone(all)
	slices.SortStableFunc(out, func(x, y CashMove) int { return cmp.Compare(size(y), size(x)) })
	for _, m := range out {
		at := slices.IndexFunc(groups, func(g CashGroup) bool {
			return m.ItemID != "" && g.ItemID == m.ItemID && g.Amount == m.Amount
		})
		if at >= 0 {
			groups[at].Days = append(groups[at].Days, m.Day)
		} else if len(groups) < mostMoves {
			groups = append(groups, CashGroup{ItemID: m.ItemID, TransactionID: m.TransactionID, Name: m.Name, Amount: m.Amount,
				Days: []time.Time{m.Day}, Overdue: m.Overdue})
		} else {
			rest = append(rest, m)
		}
	}
	return groups, rest
}

// others adds up what comes in and what goes out, each on its own.
func others(rest []CashMove) (out CashOthers, err error) {
	for _, m := range rest {
		sum := &out.Out
		if m.Amount.IsPositive() {
			sum = &out.In
		}
		if *sum == nil {
			*sum = &CashSum{Amount: money.Zero(m.Amount.Currency)}
		}
		(*sum).Count++
		if (*sum).Amount, err = (*sum).Amount.Add(m.Amount); err != nil {
			return CashOthers{}, err
		}
	}
	return out, nil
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
