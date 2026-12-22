// SPDX-License-Identifier: MIT

package recurring

import (
	"errors"
	"slices"
	"time"

	"github.com/monstercameron/CashFlux/internal/billmatch"
	"github.com/monstercameron/CashFlux/internal/bills"
	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernelread"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/settings"
)

// records is what the queries read.
type records struct {
	dates
	now, today   time.Time
	household    settings.Settings
	rates        currency.Rates
	accounts     []domain.Account
	items        []domain.Recurring
	byID         map[string]domain.Recurring
	transactions []domain.Transaction
	payments     map[string]domain.Transaction
}

func (s service) read(r kernel.Reader) (records, error) {
	b := records{now: s.k.Now(), byID: map[string]domain.Recurring{}, payments: map[string]domain.Transaction{}}
	b.today = dateutil.CalendarDayUTC(b.now)
	var err error
	if b.dates, err = readDates(r); err != nil {
		return b, err
	}
	if b.household, err = kernel.Settings(r); err != nil {
		return b, err
	}
	b.rates = kernelread.Rates(b.household)
	if b.accounts, err = kernel.List(r, kernel.Accounts); err != nil {
		return b, err
	}
	if b.items, err = kernel.List(r, kernel.Recurring); err != nil {
		return b, err
	}
	for i, item := range b.items {
		b.items[i] = byDay(item)
		b.byID[item.ID] = b.items[i]
	}
	if b.transactions, err = kernel.List(r, kernel.Transactions); err != nil {
		return b, err
	}
	for _, t := range b.transactions {
		b.payments[t.ID] = t
	}
	return b, nil
}

// value converts an amount to the household's currency; nil without an exchange rate.
func (b records) value(amount money.Money) (*money.Money, error) {
	converted, err := b.rates.Convert(amount, b.rates.Base)
	if errors.Is(err, currency.ErrUnknownRate) || errors.Is(err, currency.ErrInvalidRate) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &converted, nil
}

// settled reports whether nothing is left to do about a due date of a bill.
func (b records) settled(billID string, due time.Time) (bool, error) {
	if item, ok := bills.RecurringIDFromAccount(billID); ok {
		return b.dealtWith(item, due)
	}
	_, ok := b.marked[domain.OccurrenceKey(billID, due)]
	return ok, nil
}

// due describes one due date of a bill.
func (b records) due(bill bills.Bill, state DueState) (Due, error) {
	amount, err := bill.Amount.NegChecked()
	if err != nil {
		return Due{}, err
	}
	out := Due{BillID: bill.AccountID, DebtID: bill.AnchorAccountID, Name: bill.Name, Day: bill.DueDate, State: state,
		Amount: amount, PaidByBiller: bill.Autopay}
	if id, ok := bills.RecurringIDFromAccount(bill.AccountID); ok {
		out.ItemID, out.PostsItself = id, b.byID[id].Autopost
	} else {
		out.DebtID = bill.AccountID
	}
	return b.withPayment(out)
}

// income describes one due date of an income.
func (b records) income(item domain.Recurring, day time.Time, state DueState) (Due, error) {
	return b.withPayment(Due{ItemID: item.ID, Name: item.Label, Day: day, State: state, Amount: item.Amount,
		PostsItself: item.Autopost, PaidByBiller: item.Autopay})
}

func (b records) withPayment(d Due) (Due, error) {
	if d.ItemID != "" {
		if t, ok := b.payments[b.matched[billmatch.Key(d.ItemID, d.Day)]]; ok {
			d.TransactionID, d.Paid = t.ID, &t.Amount
		}
	}
	var err error
	d.Value, err = b.value(d.Amount)
	return d, err
}

// state works out what is known about a due date. The bill is empty for income.
func (b records) state(bill bills.Bill, item domain.Recurring, day time.Time) (DueState, error) {
	ids := []string{bills.RecurringBill(item.ID)}
	if bill.AccountID != "" {
		ids = bill.Identities()
	}
	for _, id := range ids {
		if done, err := b.settled(id, day); err != nil || done {
			return Settled, err
		}
	}
	switch {
	case item.ID != "" && day.Before(item.NextDue) && !day.Before(b.today):
		return Settled, nil // Somebody dealt with it early, and the schedule moved on.
	case bill.AccountID != "" && len(bills.FilterPaid([]bills.Bill{bill}, nil, b.transactions)) == 0:
		return Settled, nil
	case !day.Before(b.today):
		return Open, nil
	case item.ID == "" || item.Autopay || day.Before(item.NextDue):
		return Unconfirmed, nil
	default:
		return Overdue, nil
	}
}

// dues lists every due date from from to to, both included, by day.
func (b records) dues(from, to time.Time) ([]Due, error) {
	var out []Due
	all := bills.OccurrencesWithin(b.accounts, nil, from, to)
	for _, item := range b.items {
		if !item.Active() {
			continue
		}
		for _, day := range item.DueDates(from, to) {
			if item.Amount.IsNegative() {
				all = append(all, bills.Bill{AccountID: bills.RecurringBill(item.ID), Name: item.Label, Amount: item.Amount.Abs(), DueDate: day, Autopay: item.Autopay})
				continue
			}
			state, err := b.state(bills.Bill{}, item, day)
			if err != nil {
				return nil, err
			}
			d, err := b.income(item, day, state)
			if err != nil {
				return nil, err
			}
			out = append(out, d)
		}
	}
	for _, bill := range bills.DedupeObligations(all, b.items) {
		itemID, _ := bills.RecurringIDFromAccount(bill.AccountID)
		state, err := b.state(bill, b.byID[itemID], bill.DueDate)
		if err != nil {
			return nil, err
		}
		d, err := b.due(bill, state)
		if err != nil {
			return nil, err
		}
		out = append(out, d)
	}
	slices.SortStableFunc(out, func(a, b Due) int { return a.Day.Compare(b.Day) })
	return out, nil
}

// outstanding lists what has to be paid up to a day: one line for each item that is behind, and
// every open due date from today on.
func (b records) outstanding(to time.Time) ([]Due, error) {
	open, err := bills.Outstanding(b.accounts, b.items, b.transactions, b.settled, b.today, to)
	if err != nil {
		return nil, err
	}
	out := make([]Due, 0, len(open))
	for _, bill := range open {
		state := Open
		if bill.DueDate.Before(b.today) {
			state = Overdue
		}
		d, err := b.due(bill, state)
		if err != nil {
			return nil, err
		}
		out = append(out, d)
	}
	return out, nil
}

// incomes lists the income ahead up to a day.
func (b records) incomes(to time.Time) ([]Due, error) {
	var out []Due
	for _, item := range b.items {
		if !item.Active() || !item.Amount.IsPositive() {
			continue
		}
		for _, day := range item.DueDates(b.today, to) {
			state, err := b.state(bills.Bill{}, item, day)
			if err != nil {
				return nil, err
			}
			if state != Open {
				continue
			}
			d, err := b.income(item, day, state)
			if err != nil {
				return nil, err
			}
			out = append(out, d)
		}
	}
	slices.SortStableFunc(out, func(a, b Due) int { return a.Day.Compare(b.Day) })
	return out, nil
}
