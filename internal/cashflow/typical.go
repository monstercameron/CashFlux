// SPDX-License-Identifier: MIT

package cashflow

import (
	"slices"
	"time"

	"github.com/monstercameron/CashFlux/internal/accountkind"
	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/ledger"
	"github.com/monstercameron/CashFlux/internal/money"
)

// TypicalMonth is what an average month looked like lately. Its amounts are rounded once.
type TypicalMonth struct {
	Income, Spending money.Money
	// Cost is what a month takes out of the accounts: the spending, the loan payments booked as
	// transfers, and what is paid to cards beyond what was bought with them. Interest added to a loan is not
	// in it, for the payments cover it.
	Cost money.Money
	// PaidOff is the part of the cards in all Months together. It is known for the months as a whole only,
	// so it is in no Flow.
	PaidOff PaidOff
	// Months is how many whole months the averages are made of. With none, they say nothing.
	Months int
	// Flows are those months, oldest first.
	Flows []MonthFlow
	// Missing lists the currencies, sorted, of income and spending without an exchange rate, which is
	// left out.
	Missing []string
}

// MonthFlow is what came in and went out in one whole month, From the first to To the last day.
type MonthFlow struct {
	From, To         time.Time
	Income, Spending money.Money
	// Cost is the month's part of TypicalMonth.Cost, without PaidOff.
	Cost money.Money
}

// Known reports whether there was a month to look at.
func (m TypicalMonth) Known() bool { return m.Months > 0 }

// Typical averages the last whole months before the month of now, at most the number asked for. The
// month of the first record counts only when that record is from its first day: rent and salary may
// be missing in any other. Pass transactions after refunds.
//
// A bill counts once in the cost, when cash pays it: one that a card paid counts when cash pays that card. known is for this.
func Typical(transactions []domain.Transaction, accounts []domain.Account, rates currency.Rates, now time.Time, months int, known Cards) (TypicalMonth, error) {
	zero := money.Zero(rates.Base)
	out := TypicalMonth{Income: zero, Spending: zero, Cost: zero}
	first, _ := FirstDay(transactions)
	start, end, found := WholeMonths(first, now, months)
	if found == 0 {
		return out, nil
	}
	counted, missing := ledger.ConvertibleBetween(transactions, rates, start, end)
	paid, unpaid := ledger.ConvertibleBetween(paymentsBetween(transactions, accounts, start, end), rates, start, end)
	var flows []MonthFlow
	for month := start; month.Before(end); month = dateutil.AddMonths(month, 1) {
		flow, err := monthFlow(counted, paid, rates, month)
		if err != nil {
			return TypicalMonth{}, err
		}
		flows = append(flows, flow)
	}
	off, err := PaidOffCards(transactions, accounts, rates, start, end, known)
	if err != nil {
		return TypicalMonth{}, err
	}
	return AverageMonths(flows, append(missing, unpaid...), off, rates.Base)
}

// MonthSummary returns one whole calendar month's income, spending, loan-inclusive cost, and missing
// currency codes. It uses the same filtering and conversion rules as Typical so callers evaluating
// overlapping multi-month windows can summarize each month once.
func MonthSummary(transactions []domain.Transaction, accounts []domain.Account, rates currency.Rates, month time.Time) (MonthFlow, []string, error) {
	month = dateutil.MonthStart(month)
	next := dateutil.AddMonths(month, 1)
	counted, missing := ledger.ConvertibleBetween(transactions, rates, month, next)
	paid, unpaid := ledger.ConvertibleBetween(paymentsBetween(transactions, accounts, month, next), rates, month, next)
	flow, err := monthFlow(counted, paid, rates, month)
	if err != nil {
		return MonthFlow{}, nil, err
	}
	return flow, append(missing, unpaid...), nil
}

// AverageMonths averages whole-month flows and deduplicates missing currency codes using the same
// rounding rule as Typical. off is what PaidOffCards says about the same months.
func AverageMonths(flows []MonthFlow, missing []string, off PaidOff, base string) (TypicalMonth, error) {
	zero := money.Zero(base)
	out := TypicalMonth{Income: zero, Spending: zero, Cost: zero, PaidOff: off, Flows: flows, Months: len(flows)}
	missing = append(missing, off.Missing...)
	if len(missing) > 0 {
		out.Missing = slices.Compact(slices.Sorted(slices.Values(missing)))
	}
	if len(flows) == 0 {
		return out, nil
	}
	for _, flow := range flows {
		for _, sum := range []struct {
			to  *money.Money
			add money.Money
		}{{&out.Income, flow.Income}, {&out.Spending, flow.Spending}, {&out.Cost, flow.Cost}} {
			var err error
			if *sum.to, err = sum.to.Add(sum.add); err != nil {
				return TypicalMonth{}, err
			}
		}
	}
	if !off.Total.IsZero() {
		var err error
		if out.Cost, err = out.Cost.Add(off.Total); err != nil {
			return TypicalMonth{}, err
		}
	}
	for _, sum := range []*money.Money{&out.Income, &out.Spending, &out.Cost} {
		var err error
		if *sum, err = sum.MulDiv(1, int64(out.Months), money.RoundHalfAwayFromZero); err != nil {
			return TypicalMonth{}, err
		}
	}
	return out, nil
}

func monthFlow(counted, paid []domain.Transaction, rates currency.Rates, month time.Time) (MonthFlow, error) {
	next := dateutil.AddMonths(month, 1)
	flow := MonthFlow{From: month, To: next.AddDate(0, 0, -1)}
	var err error
	if flow.Income, flow.Spending, err = ledger.PeriodTotals(counted, month, next, rates); err != nil {
		return MonthFlow{}, err
	}
	if _, flow.Cost, err = ledger.PeriodTotals(paid, month, next, rates); err != nil {
		return MonthFlow{}, err
	}
	return flow, nil
}

// FirstWholeMonth returns the first day of the first month with records from its first day on. It
// may lie ahead, and there is none without a transaction.
func FirstWholeMonth(transactions []domain.Transaction) (time.Time, bool) {
	first, ok := FirstDay(transactions)
	if !ok {
		return first, false
	}
	month := dateutil.MonthStart(first)
	if first.Day() > 1 {
		month = dateutil.AddMonths(month, 1)
	}
	return month, true
}

// HasWhole reports whether records whose first is from one day have a period from its start on. In one they
// have only a part of, or nothing of, nobody can know what came in and was spent. Whatever looks back at whole
// weeks, months or years leaves such a period out.
func HasWhole(start, first time.Time) bool { return !first.IsZero() && !start.Before(first) }

// WholeMonths returns the last whole months before the month of day that the records have, at most the number
// asked for: from the first day of the first of them to before end. There are none when the records began later.
func WholeMonths(first, day time.Time, most int) (from, end time.Time, months int) {
	end = dateutil.MonthStart(day)
	for from = end; months < most && HasWhole(dateutil.AddMonths(from, -1), first); months++ {
		from = dateutil.AddMonths(from, -1)
	}
	return from, end, months
}

// FirstDay returns the day of the oldest transaction, and false when there is none with a day.
func FirstDay(transactions []domain.Transaction) (time.Time, bool) {
	var first time.Time
	for i := range transactions {
		first = Earlier(first, transactions[i].Date)
	}
	return dateutil.CalendarDayUTC(first), !first.IsZero()
}

// Earlier returns the earlier of two times, and the other one when one of them is zero.
func Earlier(a, b time.Time) time.Time {
	if a.IsZero() || !b.IsZero() && b.Before(a) {
		return b
	}
	return a
}

// MonthsCovered returns for how many tenths of a month cash lasts when a month costs that much, cut
// off, so that 2.96 months never read as the 3 that are advised. It is not known when a month costs
// nothing.
func MonthsCovered(cash, cost money.Money) (tenths int64, known bool, err error) {
	if !cost.IsPositive() {
		return 0, false, nil
	}
	tenths, err = money.MulDiv(max(cash.Amount, 0), 10, cost.Amount, money.RoundTowardZero)
	return tenths, err == nil, err
}

// paymentsBetween returns the transactions in [start, end) that are paid from the household's own
// money: those that are not on a loan, with the payments to a loan as the spending they are. A
// payment to a loan with a card or another loan is none of them: that debt is still to be paid. A transfer to a card is no payment here, for what was bought with the card is spending already. What it pays
// beyond that is in PaidOffCards.
func paymentsBetween(transactions []domain.Transaction, accounts []domain.Account, start, end time.Time) []domain.Transaction {
	var loans map[string]bool
	debts := map[string]bool{}
	for _, account := range accounts {
		debts[account.ID] = account.IsLiability()
		if accountkind.OfType(account.Type) == accountkind.Loans {
			if loans == nil {
				loans = map[string]bool{}
			}
			loans[account.ID] = true
		}
	}
	n := 0
	for i := range transactions {
		date := transactions[i].Date
		if !date.Before(start) && date.Before(end) && !loans[transactions[i].AccountID] {
			n++
		}
	}
	if n == 0 {
		return nil
	}
	out := make([]domain.Transaction, 0, n)
	for i := range transactions {
		date := transactions[i].Date
		if date.Before(start) || !date.Before(end) || loans[transactions[i].AccountID] {
			continue
		}
		txn := transactions[i]
		if loans[txn.TransferAccountID] && txn.Amount.IsNegative() && !debts[txn.AccountID] {
			txn.TransferAccountID = ""
		}
		out = append(out, txn)
	}
	return out
}
