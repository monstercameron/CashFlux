// SPDX-License-Identifier: MIT

package repay

import (
	"errors"
	"strings"
	"time"

	"github.com/monstercameron/CashFlux/internal/bills"
	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/transfer"
)

// billed returns what the household pays on a debt each month by its bill, or nil when no bill stands for the
// payment. formal/lean/CashFlux/BillDebt.lean has the rules, with the two currencies.
//
// A payment in another currency than the bill is worth what was sent, or else what the exchange rate of its day
// makes of it. So a due date that was paid stays paid when the rate changes later.
func (h Household) billed(account domain.Account, rows []domain.Transaction) (*billed, error) {
	item, ok := h.payers().Only(account.ID)
	if !ok {
		return nil, nil
	}
	if _, err := item.Amount.AbsChecked(); err != nil {
		return nil, err
	}
	out := &billed{item: item, from: dateutil.CalendarDayUTC(item.NextDue), stands: func(due time.Time) bool {
		_, ok := h.payers().In(due).StandIn(account.ID)
		return ok
	}}
	if !item.CreatedAt.IsZero() {
		out.added = dateutil.CalendarDayUTC(item.CreatedAt)
	}
	type key struct{ id, code string }
	worths := map[key]worth{}
	byID := map[string]*domain.Transaction{}
	out.worth = func(m move, code string) (worth, error) {
		if value, ok := worths[key{m.id, code}]; ok {
			return value, nil
		}
		if len(byID) == 0 {
			for i := range rows {
				byID[rows[i].ID] = &rows[i]
			}
		}
		value, err := h.worth(account, byID[m.id], m, code)
		if err == nil {
			worths[key{m.id, code}] = value
		}
		return value, err
	}
	return out, nil
}

func (h Household) worth(account domain.Account, row *domain.Transaction, m move, code string) (worth, error) {
	if paid, sent := h.sent(row, code); sent {
		return worth{paid.Amount, true, true}, nil
	}
	converted, known, always, err := h.Rates.ConvertOn(money.New(m.pay, account.Currency), code, m.day)
	return worth{converted.Amount, known, always}, err
}

// sent returns what left another account for a payment, when that was in a currency. A payment of a bill of
// €500.00 is all of it when €500.00 were sent, whatever the bank made of them and whatever the rate is now.
func (h Household) sent(row *domain.Transaction, code string) (money.Money, bool) {
	if row == nil {
		return money.Money{}, false
	}
	if !row.IsTransfer() {
		size, err := row.Amount.AbsChecked()
		return size, err == nil && size.Currency == code
	}
	if row.TransferGroupID == "" {
		return money.Money{}, false
	}
	for _, other := range h.Rows(row.TransferAccountID) {
		if other.TransferGroupID == row.TransferGroupID && other.AccountID == row.TransferAccountID && other.Amount.Currency == code && other.Amount.IsNegative() {
			size, err := other.Amount.AbsChecked()
			return size, err == nil
		}
	}
	return money.Money{}, false
}

// in returns an amount in another currency, and false without an exchange rate.
func (h Household) in(amount money.Money, code string) (money.Money, bool, error) {
	if amount.Currency == code {
		return amount, true, nil
	}
	out, err := h.Rates.Convert(amount, code)
	if errors.Is(err, currency.ErrUnknownRate) || errors.Is(err, currency.ErrInvalidRate) {
		return money.Money{}, false, nil
	}
	return out, err == nil, err
}

// settling returns the least that has to be paid in a currency so that no less than an amount arrives.
func (h Household) settling(amount money.Money, code string) (int64, bool, error) {
	out, known, err := h.in(amount, code)
	if err != nil || !known || code == amount.Currency {
		return out.Amount, known, err
	}
	back, known, err := h.in(out, amount.Currency)
	if err == nil && known && back.Amount < amount.Amount {
		out.Amount, err = money.Add(out.Amount, 1)
	}
	return out.Amount, known, err
}

// dealtOn is DealtOn for a due date of a debt, by its own bill or by the item that stands for it.
func (h Household) dealtOn(account domain.Account, due time.Time) (time.Time, error) {
	if done, err := h.Dealt(account.ID, due); err != nil || done {
		if err != nil {
			return time.Time{}, err
		}
		return h.DealtOn(account.ID, due)
	}
	item, ok := h.ItemIn(account, due)
	if !ok {
		return time.Time{}, nil
	}
	return h.DealtOn(bills.RecurringBill(item.ID), inMonth(item, due))
}

// How many months before and after its due date a payment is looked for that the app booked for it.
const (
	bookedEarly = 3
	bookedLate  = 12
)

// booked returns the due dates of a debt that the app booked payments for, by the id of the entry. Its id
// follows from the due date.
func (h Household) booked(account domain.Account, moves []move) map[string]time.Time {
	item, ok := h.Item(account)
	if !ok || item.NextDue.IsZero() {
		return nil
	}
	ids := map[string]bool{}
	var first, last time.Time
	for _, m := range moves {
		if m.pay <= 0 || !strings.HasPrefix(m.id, transfer.RowPrefix) {
			continue
		}
		ids[m.id] = true
		if first.IsZero() || m.day.Before(first) {
			first = m.day
		}
		if m.day.After(last) {
			last = m.day
		}
	}
	if len(ids) == 0 {
		return nil
	}
	out := map[string]time.Time{}
	from, to := dateutil.AddMonths(dateutil.MonthStart(first), -bookedLate), dateutil.AddMonths(dateutil.MonthStart(last), bookedEarly+1)
	at := dateutil.CalendarDayUTC(item.NextDue)
	for at.After(from) {
		before := item.DueBefore(at)
		if !before.Before(at) {
			break
		}
		at = before
	}
	for ; at.Before(to); at = item.DueAfter(at) {
		if id := transfer.RowID(bills.BookingID(item.ID, at), "in"); ids[id] {
			out[id] = ofDebt(account, at)
		}
		if !item.DueAfter(at).After(at) {
			break
		}
	}
	return out
}
