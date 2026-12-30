// SPDX-License-Identifier: MIT

package budgeting

import (
	"fmt"
	"slices"
	"time"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
)

// billTime is the payments of a bill in a period that ask for one amount, and the bill with that amount.
type billTime struct {
	bill     domain.Recurring
	payments []domain.Payment
	// paid is how many of the payments were paid at once.
	paid int
}

// byAmount groups the payments of a bill from start to before end by what they ask for, the earliest first.
// Somebody can have changed the amount in between.
func byAmount(r domain.Recurring, start, end time.Time) []billTime {
	if !end.After(start) {
		return nil
	}
	var out []billTime
	for _, payment := range r.Payments(start, end.Add(-1)) {
		then := r.For(payment.Scheduled)
		i := slices.IndexFunc(out, func(t billTime) bool { return t.bill.Amount == then.Amount })
		if i < 0 {
			i, out = len(out), append(out, billTime{bill: then})
		}
		out[i].payments = append(out[i].payments, payment)
	}
	return out
}

// asOf returns the bill with the amount of its first payment from start to before end.
func asOf(r domain.Recurring, start, end time.Time) domain.Recurring {
	if times := byAmount(r, start, end); len(times) > 0 {
		return times[0].bill
	}
	return r.For(start)
}

// billDays are days of a period in which a bill had one category and one account, and was spread over months or not.
type billDays struct {
	bill       domain.Recurring
	spread     bool
	start, end time.Time
}

// billTimes returns the days from start to before end by what the bill was in them.
func billTimes(r domain.Recurring, start, end time.Time) []billDays {
	out := []billDays{{r, r.Smooths() && r.Active(), start, end}}
	if len(r.History) == 0 && r.Active() {
		return out
	}
	versions := r.Versions()
	for _, v := range slices.Backward(versions[:len(versions)-1]) {
		last := &out[0]
		next := v.Until.AddDate(0, 0, 1)
		if !next.After(start) {
			break
		}
		was := r.As(v)
		same := last.spread == v.Spread && last.bill.CategoryID == was.CategoryID && last.bill.AccountID == was.AccountID
		switch {
		case !next.Before(last.end):
			*last = billDays{was, v.Spread, start, last.end}
		case !same:
			last.start = next
			out = slices.Insert(out, 0, billDays{was, v.Spread, start, next})
		}
	}
	return out
}

// amountTolerance is the slack, in the smallest unit of the currency, between a payment and what a bill asks
// for: 1% of it, and at least 1.
func amountTolerance(magnitude int64) int64 {
	return max(magnitude/100, 1)
}

// withinBillTolerance reports whether a payment of a day is what the bill asks for, by the exchange rate of
// that day.
func withinBillTolerance(r domain.Recurring, full money.Money, day time.Time, rates currency.Rates) bool {
	size, err := r.Amount.AbsChecked()
	if err != nil {
		return false
	}
	for _, then := range rates.On(day) {
		converted, known, err := inCurrencyOf(r, full, then)
		if err != nil || !known {
			continue
		}
		delta, err := money.Sub(converted.Amount, size.Amount)
		if err != nil {
			continue
		}
		if difference, err := money.Abs(delta); err == nil && difference <= amountTolerance(size.Amount) {
			return true
		}
	}
	return false
}

// inCurrencyOf converts a posted payment into the currency of a bill. known is false without an exchange
// rate: then nobody can say whether it paid the bill, so the bill still counts as open.
func inCurrencyOf(bill domain.Recurring, paid money.Money, rates currency.Rates) (converted money.Money, known bool, err error) {
	converted, err = rates.Convert(paid, bill.Amount.Currency)
	if currency.NoRate(err) {
		return money.Money{}, false, nil
	}
	return converted, err == nil, err
}

// postedContributions returns what the budget owns of the spending that pays a bill from start to before end:
// what fits an amount that the bill had for a payment of those days, or of the month around a shorter time.
// It counts all the days it is given: the caller passes CountedUntil as the end.
func postedContributions(budget domain.Budget, posted []domain.Transaction, r domain.Recurring, start, end time.Time, rates currency.Rates) ([]money.Money, error) {
	return postedContributionsExcept(budget, posted, r, start, end, rates, nil)
}

func postedContributionsExcept(budget domain.Budget, posted []domain.Transaction, r domain.Recurring, start, end time.Time, rates currency.Rates, skip map[string]bool) ([]money.Money, error) {
	asks := []billTime{{bill: r}}
	if len(r.PastAmounts) > 0 {
		if asks = byAmount(r, start, end); len(asks) == 0 {
			asks = byAmount(r, start.AddDate(0, -1, 0), end.AddDate(0, 1, 0))
		}
	}
	var out []money.Money
	for _, t := range posted {
		if skip[t.ID] || !dateutil.InRange(t.Date, start, end) || t.IsTransfer() || t.IsMoneyBack() {
			continue
		}
		// Membership and validity are decided by the shared contribution rule before
		// matching the full recurring charge. The offset uses only the owned portion.
		amount, ok, err := ContributionChecked(budget, t, nil)
		if err != nil {
			return nil, err
		}
		if !ok {
			continue
		}
		full, ok, err := ContributionChecked(domain.Budget{CategoryID: r.CategoryID, Direction: budget.Direction}, t, nil)
		if err != nil {
			return nil, fmt.Errorf("match recurring %q contribution: %w", r.ID, err)
		}
		if ok && slices.ContainsFunc(asks, func(at billTime) bool { return withinBillTolerance(at.bill, full, t.Date, rates) }) {
			out = append(out, amount)
		}
	}
	return out, nil
}
