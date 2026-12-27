// SPDX-License-Identifier: MIT

package emergencyfund

import (
	"fmt"
	"slices"
	"time"

	"github.com/monstercameron/CashFlux/internal/budgeting"
	"github.com/monstercameron/CashFlux/internal/budgetview/recurring"
	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/reports"
	"github.com/monstercameron/CashFlux/internal/txnclassify"
)

// TrailingMonths is how many whole months of spending the essential month rests on.
const TrailingMonths = 3

// Records are the household's records an essential month is worked out from.
type Records struct {
	Recurring []domain.Recurring
	// Accounts say which debts are archived: the bills of those wait.
	Accounts   []domain.Account
	Categories []domain.Category
	// Ledger is every transaction, with refunds taken off their purchases.
	Ledger budgeting.NettedLedger
	// Rates convert everything to Rates.Base.
	Rates currency.Rates
	Now   time.Time
}

// bill is a commitment whose bookings are looked for one by one.
type bill struct {
	category string // empty when the commitment names none
	amount   int64
	bookings int64 // how many can be in the months looked at
}

// spent is a part of a transaction in an essential category.
type spent struct {
	category string
	amount   int64
}

// Derive works out what an essential month costs: every recurring expense that is not paused or
// cancelled, at its cost for a month, plus what the last whole months show for essential categories
// (fixed and non-monthly ones) beyond those commitments. It averages the months there are records
// for, TrailingMonths at most.
//
// It is an estimate. A bill and its booking are the same money, so the booking must not count on top
// of the bill, and which transaction is a booking is told by its category: what a category shows
// counts only as far as it exceeds the bills in it. A bill that comes less than monthly, or that
// names no category, takes away the booking of its amount instead.
//
// The error is an exchange rate that is missing or an amount too large: there is no essential month
// then, rather than one that is too small.
func Derive(r Records) (Basis, error) {
	basis := Basis{Currency: r.Rates.Base}
	essential := make(map[string]bool, len(r.Categories))
	for _, c := range r.Categories {
		class := c.ClassOf()
		essential[c.ID] = class == domain.ClassFixed || class == domain.ClassNonMonthly
	}
	from, to, months := window(r.Ledger, r.Now)
	covered := make(map[string]int64) // by category, what its monthly bills come to in a month
	coveredYearly := make(map[string]int64)
	catAllYearly := make(map[string]bool)
	var fixedYearly int64
	fixedAllYearly := true
	var bills []bill
	for _, item := range r.Recurring {
		if !item.Amount.IsNegative() || !item.Active() || txnclassify.PaysArchived(item, r.Accounts) {
			continue
		}
		var monthly, yearly int64
		hasYear := false
		var err error
		if y, yErr := money.Mul(item.Amount.Amount, item.Cadence.TimesAYear()); yErr == nil {
			yearly, err = inBase(y, item.Amount.Currency, r.Rates)
			if err == nil {
				hasYear = true
				monthly, err = money.MulDiv(yearly, 1, 12, money.RoundHalfAwayFromZero)
			}
		} else {
			monthly, err = recurring.MonthlyEquivalent(item)
			if err == nil {
				monthly, err = inBase(monthly, item.Amount.Currency, r.Rates)
			}
		}
		if err != nil {
			return Basis{}, fmt.Errorf("emergencyfund: %s: %w", item.ID, err)
		}
		if basis.FixedMonthlyMinor, err = money.Add(basis.FixedMonthlyMinor, monthly); err != nil {
			return Basis{}, fmt.Errorf("emergencyfund: commitments: %w", err)
		}
		if hasYear && fixedAllYearly {
			if ySum, yErr := money.Add(fixedYearly, yearly); yErr == nil {
				fixedYearly = ySum
			} else {
				fixedAllYearly = false
			}
		} else {
			fixedAllYearly = false
		}
		times := item.Cadence.TimesAYear()
		switch {
		case essential[item.CategoryID] && times >= 12:
			if covered[item.CategoryID], err = money.Add(covered[item.CategoryID], monthly); err != nil {
				return Basis{}, fmt.Errorf("emergencyfund: commitments: %w", err)
			}
			if _, seen := catAllYearly[item.CategoryID]; !seen {
				catAllYearly[item.CategoryID] = true
			}
			if hasYear && catAllYearly[item.CategoryID] {
				if ySum, yErr := money.Add(coveredYearly[item.CategoryID], yearly); yErr == nil {
					coveredYearly[item.CategoryID] = ySum
				} else {
					catAllYearly[item.CategoryID] = false
				}
			} else {
				catAllYearly[item.CategoryID] = false
			}
		case essential[item.CategoryID] || item.CategoryID == "":
			amount, err := inBase(item.Amount.Amount, item.Amount.Currency, r.Rates)
			if err != nil {
				return Basis{}, fmt.Errorf("emergencyfund: %s: %w", item.ID, err)
			}
			bills = append(bills, bill{category: item.CategoryID, amount: amount, bookings: (times*months + 11) / 12})
		}
	}
	if fixedAllYearly {
		if m, err := money.MulDiv(fixedYearly, 1, 12, money.RoundHalfAwayFromZero); err == nil {
			basis.FixedMonthlyMinor = m
		}
	}
	for category, allY := range catAllYearly {
		if allY {
			if m, err := money.MulDiv(coveredYearly[category], 1, 12, money.RoundHalfAwayFromZero); err == nil {
				covered[category] = m
			}
		}
	}
	if months == 0 {
		return basis, nil
	}
	rows, err := essentialRows(r, essential, from, to)
	if err != nil {
		return Basis{}, err
	}
	totals := make(map[string]int64)
	for _, row := range withoutBookings(rows, bills) {
		if totals[row.category], err = money.Add(totals[row.category], row.amount); err != nil {
			return Basis{}, fmt.Errorf("emergencyfund: essential spending: %w", err)
		}
	}
	var beyond int64
	for category, total := range totals {
		billed, err := money.Mul(covered[category], months)
		if err != nil {
			return Basis{}, fmt.Errorf("emergencyfund: commitments: %w", err)
		}
		if total <= billed {
			continue
		}
		if beyond, err = money.Add(beyond, total-billed); err != nil {
			return Basis{}, fmt.Errorf("emergencyfund: essential spending: %w", err)
		}
	}
	basis.EssentialSpendMonthlyMinor, err = money.MulDiv(beyond, 1, months, money.RoundHalfAwayFromZero)
	if err != nil {
		return Basis{}, err
	}
	if _, err = basis.EssentialMonthlyMinorChecked(); err != nil {
		return Basis{}, fmt.Errorf("emergencyfund: essential month: %w", err)
	}
	return basis, nil
}

// window returns the whole months to average, and how many there are: none before the first record.
func window(all []domain.Transaction, now time.Time) (from, to time.Time, months int64) {
	to = dateutil.MonthStart(now)
	var first time.Time
	for _, t := range all {
		if first.IsZero() || t.Date.Before(first) {
			first = t.Date
		}
	}
	from = to
	for months < TrailingMonths && !first.IsZero() && dateutil.MonthStart(first).Before(from) {
		from = dateutil.AddMonths(from, -1)
		months++
	}
	return from, to, months
}

func essentialRows(r Records, essential map[string]bool, from, to time.Time) ([]spent, error) {
	var rows []spent
	for _, t := range r.Ledger {
		if (!t.IsExpense() && !t.IsMoneyBack()) || !dateutil.InRange(t.Date, from, to) {
			continue
		}
		parts, err := reports.SpendingByCategoryChecked(budgeting.NettedLedger{t}, from, to, r.Rates)
		if err != nil {
			return nil, fmt.Errorf("emergencyfund: transaction %s: %w", t.ID, err)
		}
		for _, part := range parts {
			if essential[part.CategoryID] {
				rows = append(rows, spent{category: part.CategoryID, amount: part.Amount})
			}
		}
	}
	return rows, nil
}

// withoutBookings takes the bookings of the bills out of rows: for a bill with a category the rows
// in it that are at most a tenth away from its amount, the closest first, and for one without a
// category only rows of exactly its amount.
func withoutBookings(rows []spent, bills []bill) []spent {
	for _, b := range bills {
		for range b.bookings {
			best, distance := -1, b.amount/10
			if b.category == "" {
				distance = 0
			}
			for i, row := range rows {
				away := max(row.amount, b.amount) - min(row.amount, b.amount)
				if (b.category == "" || row.category == b.category) && (away < distance || (away == distance && best < 0)) {
					best, distance = i, away
				}
			}
			if best < 0 {
				break
			}
			rows = slices.Delete(rows, best, best+1)
		}
	}
	return rows
}

// inBase returns the size of an amount in the base currency.
func inBase(minor int64, code string, rates currency.Rates) (int64, error) {
	size, err := money.Abs(minor)
	if err != nil {
		return 0, err
	}
	converted, err := rates.Convert(money.New(size, code), rates.Base)
	return converted.Amount, err
}
