// SPDX-License-Identifier: MIT

package recurring

import (
	"context"
	"slices"
	"time"

	"github.com/monstercameron/CashFlux/internal/bills"
	"github.com/monstercameron/CashFlux/internal/cancelwatch"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernelread"
	"github.com/monstercameron/CashFlux/internal/kernelread/dues"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/repay"
	"github.com/monstercameron/CashFlux/internal/smoothing"
)

// A detail shows the next aheadShown due dates and the last pastShown payments. It looks for them
// yearsAround years around today, so that a yearly bill has all three.
const (
	aheadShown  = 3
	pastShown   = 6
	yearsAround = 4
)

func (s service) Item(ctx context.Context, id string) (Detail, error) {
	return s.ItemOn(ctx, id, time.Time{})
}

func (s service) ItemOn(ctx context.Context, id string, day time.Time) (Detail, error) {
	var target time.Time
	if !day.IsZero() {
		target = dateutil.CalendarDayUTC(day)
	}
	return kernel.Query(ctx, s.k, func(r kernel.Reader) (Detail, error) {
		b, _, err := s.register(r, View{})
		if err != nil {
			return Detail{}, err
		}
		if repeats, ok := bills.RecurringIDFromAccount(id); ok {
			id = repeats
		}
		item, ok := b.items[id]
		if !ok {
			if _, err := requireLive(r, id); err != nil {
				return Detail{}, err
			}
			return Detail{}, kernel.ErrNotFound
		}
		out := Detail{Item: item}
		if err := b.around(&out, target); err != nil || item.Minimum {
			return out, err
		}
		if out.Payments, err = b.paymentCount(r, id); err != nil {
			return Detail{}, err
		}
		if out.Movable, err = b.movable(id); err != nil {
			return out, err
		}
		goals, err := kernel.List(r, kernel.Goals)
		if err != nil {
			return out, err
		}
		if goal, ok := smoothing.SmoothingGoalFor(goals, id); ok {
			out.GoalID, out.Goal = goal.ID, goal.Name
		}
		review, err := b.review(r)
		if err != nil {
			return out, err
		}
		for i, rise := range review.Prices {
			if rise.ItemID == id {
				out.Price = &review.Prices[i]
			}
		}
		for i, stop := range review.Stopped {
			if stop.ItemID == id {
				out.Stopped = &review.Stopped[i]
			}
		}
		for i, c := range review.Charging {
			if c.ItemID == id || c.ItemID == "" && cancelwatch.SameName(c.Name, item.Name) {
				out.Charging = &review.Charging[i]
			}
		}
		for i, offer := range review.CardOffers {
			if offer.ItemID == id {
				out.CardOffer = &review.CardOffers[i]
			}
		}
		out.PaidMore = out.paidMore()
		return out, nil
	})
}

func (b register) paymentCount(r kernel.Reader, id string) (int, error) {
	paid, err := b.billPayments(r, id)
	return paid.Count, err
}

func (b register) billPayments(r kernel.Reader, id string) (kernelread.BillPaymentSet, error) {
	return kernelread.BillPayments(r, id, kernelread.BillPaymentBooks{
		Today:    b.Today,
		Now:      b.now,
		Accounts: b.Accounts,
		Items:    b.Items,
		Matched:  b.Matched,
		Marked:   b.Marked,
		Payable:  func() (repay.Household, error) { return b.Payable(), nil },
		EachTxn: func(fn func(*domain.Transaction) error) error {
			for i := range b.Transactions {
				if err := fn(&b.Transactions[i]); err != nil {
					return err
				}
			}
			return nil
		},
		HasTxn: func(txnID string) bool {
			_, ok := b.Payment(txnID)
			return ok
		},
	})
}

// paidMore is the last payment of an item in use when it was more than expected and nothing else says so.
func (d Detail) paidMore() *money.Money {
	if d.Price != nil || !d.InUse() || len(d.Past) == 0 || d.Past[0].Over == nil || d.Past[0].Paid == nil {
		return nil
	}
	paid, err := d.Past[0].Paid.AbsChecked()
	if err != nil || !paid.IsPositive() || paid.Currency != d.Amount.Currency {
		return nil
	}
	return &paid
}

// behindWith makes the first pay that did not come the due date to act on, with how many more did not since then.
func (b register) behindWith(out *Detail) error {
	gone, err := b.Absent()
	if err != nil || out.Bill != nil {
		return err
	}
	gone = slices.DeleteFunc(gone, func(d dues.Due) bool { return d.ItemID != out.ID })
	if len(gone) == 0 {
		return nil
	}
	gone[0].Missed = len(gone) - 1
	row, err := b.row(gone[0])
	out.Bill = &row
	return err
}

// around fills in the due dates of an item: the one to act on, the next ones and the paid ones.
// When target is non-zero and matches a scheduled occurrence, Detail.Bill is set to that occurrence.
func (b register) around(out *Detail, target time.Time) error {
	is := func(d dues.Due) bool {
		if out.Minimum {
			return d.ItemID == "" && d.BillID == out.ID
		}
		return d.ItemID == out.ID
	}
	// Only this item and its debt, so that a long list does not slow it down.
	near := b.Book
	near.Items, near.Accounts = nil, nil
	if item, ok := b.Book.Item(out.ID); ok {
		near.Items = append(near.Items, item)
	}
	if debt, ok := b.Account(out.DebtID); ok {
		near.Accounts = append(near.Accounts, debt)
	}
	all, err := near.Between(b.Today.AddDate(-yearsAround, 0, 0), b.Today.AddDate(yearsAround, 0, 0))
	if err != nil {
		return err
	}
	ahead, err := b.Ahead(b.Today)
	if err != nil {
		return err
	}
	// Ahead knows a late bill once, with how many more are open. What follows comes from the full list.
	if at := slices.IndexFunc(ahead, func(d dues.Due) bool { return is(d) && (d.State == Waiting || d.State == Overdue) }); at >= 0 {
		row, err := b.row(ahead[at])
		if err != nil {
			return err
		}
		out.Bill = &row
	}
	if err := b.behindWith(out); err != nil {
		return err
	}
	if err := b.fillPastAndAhead(out, all, is); err != nil {
		return err
	}
	if !target.IsZero() && (out.Bill == nil || !out.Bill.Day.Equal(target) && !out.Bill.Named().Equal(target)) {
		if d, ok := pickOccurrence(all, is, target); ok {
			row, err := b.row(d)
			if err != nil {
				return err
			}
			out.Bill = &row
		}
	}
	return nil
}

func (b register) fillPastAndAhead(out *Detail, all []dues.Due, is func(dues.Due) bool) error {
	for _, d := range slices.Backward(all) {
		if !is(d) || d.State != Settled && d.State != Skipped {
			continue
		}
		row, err := b.row(d)
		if err != nil {
			return err
		}
		if len(out.Past) < pastShown {
			out.Past = append(out.Past, row)
		}
		if d.Paid == nil {
			continue
		}
		out.Since = d.PaidOn
		if paid, err := d.Paid.AbsChecked(); err != nil {
			return err
		} else if out.Lowest == nil || paid.Currency == out.Lowest.Currency && paid.Amount < out.Lowest.Amount {
			out.Lowest = &paid
		}
	}
	for _, d := range all {
		if !is(d) || d.State != Open || len(out.Ahead) == aheadShown {
			continue
		}
		row, err := b.row(d)
		if err != nil {
			return err
		}
		out.Ahead = append(out.Ahead, row)
	}
	if out.Bill == nil && len(out.Ahead) > 0 {
		out.Bill = &out.Ahead[0]
	}
	return nil
}

func pickOccurrence(all []dues.Due, is func(dues.Due) bool, target time.Time) (dues.Due, bool) {
	if i := slices.IndexFunc(all, func(d dues.Due) bool { return is(d) && d.Day.Equal(target) }); i >= 0 {
		return all[i], true
	}
	if i := slices.IndexFunc(all, func(d dues.Due) bool { return is(d) && d.Named().Equal(target) }); i >= 0 {
		return all[i], true
	}
	return dues.Due{}, false
}

// Later suggests other days for bills that are due shortly before an income.
func (s service) Later(ctx context.Context) ([]LaterDay, error) {
	return kernel.Query(ctx, s.k, func(r kernel.Reader) ([]LaterDay, error) {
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
		return b.later(f)
	})
}

// A bill is worth moving when it is due in the week before an income, to the day after it.
const (
	laterDays  = 7
	laterShown = 5
)

func (b records) later(f dues.Forecast) ([]LaterDay, error) {
	if !f.Known || len(f.Start.Missing)+len(f.Overdrawn.Missing) > 0 {
		return nil, nil
	}
	var stopDay time.Time
	hasStop := false
	if stop := slices.IndexFunc(f.Events, func(d dues.Due) bool { return d.Value == nil }); stop >= 0 {
		stopDay, hasStop = f.Events[stop].Day, true
	}
	baseLow := f.Low.Amount
	if hasStop {
		low, ok := lowestBefore(f.Days, stopDay)
		if !ok {
			return nil, nil
		}
		baseLow = low.Amount
	}
	var out []LaterDay
	seen := map[string]bool{}
	for i, d := range f.Events {
		if hasStop && !d.Day.Before(stopDay) {
			continue
		}
		item, ok := b.Item(d.ItemID)
		if !ok || d.State != Open || !d.Amount.IsNegative() || d.Value == nil || item.Cadence.Months() == 0 || seen[item.ID] {
			continue
		}
		seen[item.ID] = true
		best := LaterDay{ItemID: item.ID, Name: d.Name, Day: d.Day}
		for _, income := range f.Events {
			day := income.Day.AddDate(0, 0, 1)
			if hasStop && !day.Before(stopDay) {
				continue
			}
			if income.State != Open || !income.Amount.IsPositive() || !income.Day.After(d.Day) || income.Day.After(d.Day.AddDate(0, 0, laterDays)) || day.After(f.To) {
				continue
			}
			low, err := lowWithoutLimit(f, i, day, stopDay)
			if err != nil {
				return nil, err
			}
			gain, err := low.Sub(baseLow)
			if err != nil {
				return nil, err
			}
			if gain.IsPositive() && gain.Amount > best.Gain.Amount {
				best.New, best.Gain = day, gain
			}
		}
		if best.Gain.IsPositive() {
			out = append(out, best)
		}
	}
	slices.SortStableFunc(out, func(a, b LaterDay) int {
		switch {
		case a.Gain.Amount > b.Gain.Amount:
			return -1
		case a.Gain.Amount < b.Gain.Amount:
			return 1
		}
		return 0
	})
	return out[:min(len(out), laterShown)], nil
}

// lowWithout returns the lowest balance when one payment is made on a later day.
func lowWithout(f dues.Forecast, event int, day time.Time) (money.Money, error) {
	return lowWithoutLimit(f, event, day, time.Time{})
}

// lowWithoutLimit is lowWithout restricted to days strictly before limit when limit is non-zero.
func lowWithoutLimit(f dues.Forecast, event int, day, limit time.Time) (low money.Money, err error) {
	moved := f.Events[event]
	found := false
	for _, balance := range f.Days {
		if !limit.IsZero() && !balance.Day.Before(limit) {
			break
		}
		amount := balance.Amount
		if !balance.Day.Before(moved.Day) && balance.Day.Before(day) {
			if amount, err = amount.Sub(*moved.Value); err != nil {
				return low, err
			}
		}
		if !found || amount.Amount < low.Amount {
			low, found = amount, true
		}
	}
	return low, nil
}
