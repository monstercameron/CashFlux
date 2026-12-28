// SPDX-License-Identifier: MIT

package emergencyfund

import (
	"fmt"
	"slices"
	"time"

	"github.com/monstercameron/CashFlux/internal/budgeting"
	"github.com/monstercameron/CashFlux/internal/budgetview/recurring"
	"github.com/monstercameron/CashFlux/internal/cashflow"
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
// (fixed and non-monthly ones) beyond those commitments. It averages the months that the records
// have from their first day on, TrailingMonths at most. Without one the bills are all that is known.
//
// It is an estimate. A bill and its booking are the same money, so the booking must not count on top
// of the bill, and which transaction is a booking is told by its category: what a category shows
// counts only as far as it exceeds the bills in it. A bill that comes less than monthly, or that
// names no category, takes away the booking of its amount instead.
//
// The error is an exchange rate that is missing or an amount too large: there is no essential month
// then, rather than one that is too small.
func Derive(r Records) (Basis, error) {
	first, _ := cashflow.FirstDay(r.Ledger)
	from, to, count := cashflow.WholeMonths(first, r.Now, TrailingMonths)
	basis := Basis{Currency: r.Rates.Base, Months: count}
	months := int64(count)
	essential := make(map[string]bool, len(r.Categories))
	for _, c := range r.Categories {
		class := c.ClassOf()
		essential[c.ID] = class == domain.ClassFixed || class == domain.ClassNonMonthly
	}
	owed, err := commitmentsOf(r, essential, months)
	if err != nil {
		return Basis{}, err
	}
	basis.FixedMonthlyMinor = owed.all.perMonth()
	if months == 0 {
		return basis, nil
	}
	rows, err := essentialRows(r, essential, from, to)
	if err != nil {
		return Basis{}, err
	}
	beyond, err := beyondBills(withoutBookings(rows, owed.bills), owed.covered, months)
	if err != nil {
		return Basis{}, err
	}
	if basis.EssentialSpendMonthlyMinor, err = money.MulDiv(beyond, 1, months, money.RoundHalfAwayFromZero); err != nil {
		return Basis{}, err
	}
	if _, err = basis.EssentialMonthlyMinorChecked(); err != nil {
		return Basis{}, fmt.Errorf("emergencyfund: essential month: %w", err)
	}
	return basis, nil
}

// cost is what bills come to. Whole years are added up, so that the total is rounded to a month once.
// Where a year is too large a number, the months rounded one by one have to do.
type cost struct {
	month, year int64
	noYear      bool
}

func costOf(item domain.Recurring, rates currency.Rates) (cost, error) {
	year, err := money.Mul(item.Amount.Amount, item.Cadence.TimesAYear())
	if err != nil {
		month, err := recurring.MonthlyEquivalent(item)
		if err == nil {
			month, err = inBase(month, item.Amount.Currency, rates)
		}
		return cost{month: month, noYear: true}, err
	}
	if year, err = inBase(year, item.Amount.Currency, rates); err != nil {
		return cost{}, err
	}
	month, err := money.MulDiv(year, 1, 12, money.RoundHalfAwayFromZero)
	return cost{month: month, year: year}, err
}

func (c cost) add(other cost) (cost, error) {
	month, err := money.Add(c.month, other.month)
	if err != nil {
		return cost{}, fmt.Errorf("emergencyfund: commitments: %w", err)
	}
	year, tooLarge := money.Add(c.year, other.year)
	return cost{month: month, year: year, noYear: c.noYear || other.noYear || tooLarge != nil}, nil
}

func (c cost) perMonth() int64 {
	if !c.noYear {
		if month, err := money.MulDiv(c.year, 1, 12, money.RoundHalfAwayFromZero); err == nil {
			return month
		}
	}
	return c.month
}

// commitments are the bills of a household.
type commitments struct {
	all     cost
	covered map[string]cost // the monthly bills of each essential category
	bills   []bill          // the others that a transaction in an essential category can be a booking of
}

func commitmentsOf(r Records, essential map[string]bool, months int64) (commitments, error) {
	out := commitments{covered: map[string]cost{}}
	for _, item := range r.Recurring {
		if !item.Amount.IsNegative() || !item.Active() || txnclassify.PaysArchived(item, r.Accounts) {
			continue
		}
		one, err := costOf(item, r.Rates)
		if err != nil {
			return commitments{}, fmt.Errorf("emergencyfund: %s: %w", item.ID, err)
		}
		if out.all, err = out.all.add(one); err != nil {
			return commitments{}, err
		}
		times := item.Cadence.TimesAYear()
		switch {
		case essential[item.CategoryID] && times >= 12:
			if out.covered[item.CategoryID], err = out.covered[item.CategoryID].add(one); err != nil {
				return commitments{}, err
			}
		case essential[item.CategoryID] || item.CategoryID == "":
			amount, err := inBase(item.Amount.Amount, item.Amount.Currency, r.Rates)
			if err != nil {
				return commitments{}, fmt.Errorf("emergencyfund: %s: %w", item.ID, err)
			}
			out.bills = append(out.bills, bill{category: item.CategoryID, amount: amount, bookings: (times*months + 11) / 12})
		}
	}
	return out, nil
}

// beyondBills adds up what each category shows in all the months beyond the monthly bills in it.
func beyondBills(rows []spent, covered map[string]cost, months int64) (int64, error) {
	totals := make(map[string]int64)
	for _, row := range rows {
		var err error
		if totals[row.category], err = money.Add(totals[row.category], row.amount); err != nil {
			return 0, fmt.Errorf("emergencyfund: essential spending: %w", err)
		}
	}
	var beyond int64
	for category, total := range totals {
		billed, err := money.Mul(covered[category].perMonth(), months)
		if err != nil {
			return 0, fmt.Errorf("emergencyfund: commitments: %w", err)
		}
		if total <= billed {
			continue
		}
		if beyond, err = money.Add(beyond, total-billed); err != nil {
			return 0, fmt.Errorf("emergencyfund: essential spending: %w", err)
		}
	}
	return beyond, nil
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
