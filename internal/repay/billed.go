// SPDX-License-Identifier: MIT

package repay

import (
	"strings"
	"sync"
	"time"

	"github.com/monstercameron/CashFlux/internal/bills"
	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/transfer"
)

// worthOf returns what the payments on a debt are worth in other currencies. formal/lean/CashFlux/BillDebt.lean has the
// rules, with the two currencies.
//
// A payment in another currency than the bill is worth what was sent, or else what the exchange rate of its day
// makes of it. So a due date that was paid stays paid when the rate changes later.
func (h Household) worthOf(account domain.Account, rows []domain.Transaction) func(m move, code string) (worth, error) {
	type key struct{ id, code string }
	var mu sync.Mutex
	worths := map[key]worth{}
	byID := map[string]*domain.Transaction{}
	return func(m move, code string) (worth, error) {
		mu.Lock()
		if value, ok := worths[key{m.id, code}]; ok {
			mu.Unlock()
			return value, nil
		}
		if len(byID) == 0 {
			for i := range rows {
				byID[rows[i].ID] = &rows[i]
			}
		}
		row := byID[m.id]
		mu.Unlock()
		value, err := h.worth(account, row, m, code)
		if err == nil {
			mu.Lock()
			worths[key{m.id, code}] = value
			mu.Unlock()
		}
		return value, err
	}
}

func (h Household) worth(account domain.Account, row *domain.Transaction, m move, code string) (worth, error) {
	if paid, sent := h.sent(row, code); sent {
		return worth{paid.Amount, true, true}, nil
	}
	// Simulated future payments (~planned, created by payingWithPlan) are sized from the bill using
	// today's current exchange rate, so they must not pick up an earlier superseded rate from the
	// same day via ConvertOn.
	if row != nil && row.TransferAccountID == "~planned" {
		converted, err := h.Rates.Convert(money.New(m.pay, account.Currency), code)
		if currency.NoRate(err) {
			return worth{}, nil
		}
		return worth{converted.Amount, err == nil, err == nil}, err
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
	if currency.NoRate(err) {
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

// How many months before and after its due date a payment is looked for first that the app booked for it. When there is none, the due
// dates of the bill from ten years before on are gone through: somebody can pay one years later.
const (
	bookedEarly = 12
	bookedLate  = 12
)

// bookedDues returns the due dates of the bills of a debt that the app booked payments for, by the id of the entry. Its id
// follows from the due date.
func bookedDues(paying []domain.Recurring, moves []move) map[string]bookedFor {
	ids := map[string]bool{}
	var first, last time.Time
	for _, m := range moves {
		if m.pay <= 0 || m.day.IsZero() || dateutil.Mistyped(m.day) || !strings.HasPrefix(m.id, transfer.RowPrefix) {
			continue
		}
		ids[m.id] = true
		if first.IsZero() || m.day.Before(first) {
			first = m.day
		}
		last = later(last, m.day)
	}
	if len(ids) == 0 {
		return nil
	}
	out := map[string]bookedFor{}
	look := func(item domain.Recurring, from, to time.Time) {
		for _, due := range item.DueDates(from, to.AddDate(0, 0, -1)) {
			due = dateutil.CalendarDayUTC(due)
			if id := transfer.RowID(bills.BookingID(item.ID, due), "in"); ids[id] {
				out[id] = bookedFor{bills.RecurringBill(item.ID), due}
			}
		}
	}
	from, to := dateutil.AddMonths(dateutil.MonthStart(first), -bookedLate), dateutil.AddMonths(dateutil.MonthStart(last), bookedEarly+1)
	for _, item := range paying {
		look(item, from, to)
	}
	for _, item := range paying {
		if begins := listedSince(item); len(out) < len(ids) && begins.Before(from) {
			look(item, begins, from)
		}
	}
	return out
}

// tenYears is how many months before its next due date, or before the day on which it was added, a bill is gone through: the next due date
// moves on with each payment, and a bill can be added with one that has passed.
const tenYears = 120

// listedSince is a day before everything that a bill can have asked for.
func listedSince(item domain.Recurring) time.Time {
	day := item.NextDue
	if !item.CreatedAt.IsZero() && item.CreatedAt.Before(day) {
		day = item.CreatedAt
	}
	return dateutil.AddMonths(dateutil.MonthStart(dateutil.CalendarDayUTC(day)), -tenYears)
}
