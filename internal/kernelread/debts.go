// SPDX-License-Identifier: MIT

package kernelread

import (
	"cmp"
	"errors"
	"math"
	"slices"
	"strings"
	"time"

	"github.com/monstercameron/CashFlux/internal/accountkind"
	"github.com/monstercameron/CashFlux/internal/bills"
	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/freshness"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/ledger"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/reconcile"
	"github.com/monstercameron/CashFlux/internal/repay"
)

// Debts is what the pages about debts, loans and cards are worked out from. They ask it what is owed,
// what was paid and by which terms a debt is paid off, so that they never disagree.
type Debts struct {
	// Now is this moment, and Today its day as transactions store one.
	Now, Today time.Time
	Rates      currency.Rates
	// InUse are the accounts that are not archived, by name.
	InUse []domain.Account

	windows freshness.Windows
	rows    map[string][]domain.Transaction
	stored  map[string]money.Money
	items   []domain.Recurring
	settled bills.Settled
}

// ReadDebts loads them. now is the kernel's clock.
func ReadDebts(r kernel.Reader, now time.Time) (*Debts, error) {
	d := &Debts{Now: now, Today: dateutil.CalendarDayUTC(now), rows: map[string][]domain.Transaction{}}
	household, err := kernel.Settings(r)
	if err != nil {
		return nil, err
	}
	d.Rates, d.windows = Rates(household), FreshnessWindows(household)
	accounts, err := kernel.List(r, kernel.Accounts)
	if err != nil {
		return nil, err
	}
	for _, account := range accounts {
		if !account.Archived {
			d.InUse = append(d.InUse, account)
		}
	}
	slices.SortFunc(d.InUse, func(x, y domain.Account) int {
		return cmp.Or(cmp.Compare(strings.ToLower(x.Name), strings.ToLower(y.Name)), cmp.Compare(x.ID, y.ID))
	})
	all, err := kernel.List(r, kernel.Transactions)
	if err != nil {
		return nil, err
	}
	for _, row := range all {
		d.rows[row.AccountID] = append(d.rows[row.AccountID], row)
		if row.BillAccountID != "" && row.BillAccountID != row.AccountID {
			d.rows[row.BillAccountID] = append(d.rows[row.BillAccountID], row)
		}
	}
	// The error is about the first account that could not be worked out; all of those are missing.
	d.stored, _ = ledger.BalancesThrough(d.InUse, all, d.Today)
	if d.items, err = Recurring(r); err != nil {
		return nil, err
	}
	d.settled, err = Settled(r)
	return d, err
}

// Stated returns what an account holds at the end of today as a person reads it, so money owed is
// negative. It is false when that cannot be worked out. The lowest balance there is has a debt that is
// no amount any more, so it is not known either.
func (d *Debts) Stated(account domain.Account) (int64, bool) {
	stored, ok := d.stored[account.ID]
	stated := reconcile.Stated(stored.Amount, reconcile.ConventionFor(account))
	return stated, ok && stated != math.MinInt64
}

// Rows returns the entries of an account and the expenses that were linked to its bill.
func (d *Debts) Rows(accountID string) []domain.Transaction { return d.rows[accountID] }

// Terms returns by which terms a debt is paid off from today on.
func (d *Debts) Terms(account domain.Account) (repay.Terms, error) {
	stated, _ := d.Stated(account)
	first, day := repay.Next(account, d.Today)
	return repay.Of(account, stated, Includes(account), first, day)
}

// Unbooked is the interest of the payments on a loan that was never booked since its balance was last
// confirmed (#561). What is owed is that much higher than the balance says. It is zero for a card and
// for a loan without a rate or a balance.
func (d *Debts) Unbooked(account domain.Account) (int64, error) {
	if _, known := d.Stated(account); !known || !account.IsInstallment() {
		return 0, nil
	}
	return repay.NewBook(account, d.rows[account.ID], d.Now).Missing(d.Today)
}

// Includes is the part of the monthly payment of a loan that pays for something else, or zero.
func Includes(account domain.Account) int64 {
	if account.PaymentIncludes == nil {
		return 0
	}
	return max(0, account.PaymentIncludes.Amount)
}

// Payments returns the payments of a debt. What somebody marked as paid in Bills counts, for the bill
// of the debt itself and for a monthly one that stands for it.
func (d *Debts) Payments(account domain.Account) (*repay.Payments, error) {
	stated, known := d.Stated(account)
	own := d.bills(account)
	return repay.NewPayments(account, d.rows[account.ID], stated, known, d.Today, func(due time.Time) (bool, error) {
		for _, id := range own {
			if done, err := d.settled(id, due); err != nil || done {
				return done, err
			}
		}
		return false, nil
	})
}

// HasBill reports whether a bill in use pays a debt.
func (d *Debts) HasBill(account domain.Account) bool {
	return account.DueDayOfMonth > 0 && account.MinPayment.Amount > 0 || len(d.bills(account)) > 1
}

// bills are the ids under which Bills knows the payments of a debt: its own, and those of monthly
// items for the same amount on the same day, which Bills shows as one with it.
func (d *Debts) bills(account domain.Account) []string {
	out := []string{account.ID}
	for _, item := range d.items {
		if item.Active() && item.Cadence == domain.CadenceMonthly && account.DueDayOfMonth > 0 && !account.MinPayment.IsZero() &&
			item.Amount == account.MinPayment.Neg() && !item.NextDue.IsZero() &&
			dateutil.CalendarDayUTC(item.NextDue).Equal(bills.NextDue(account.DueDayOfMonth, item.NextDue)) {
			out = append(out, bills.RecurringBill(item.ID))
		}
	}
	return out
}

// Checked is the day somebody last confirmed the balance of an account, or zero, and old whether that
// is too long ago.
func (d *Debts) Checked(account domain.Account) (day time.Time, old bool) {
	if !account.BalanceAsOf.IsZero() {
		day = dateutil.CalendarDayUTC(account.BalanceAsOf.In(d.Now.Location()))
	}
	return day, accountkind.Confirmable(account) && freshness.IsStale(account, d.windows, d.Now)
}

// DayOwed is what was owed at the end of a day, in the base currency.
type DayOwed struct {
	Day  time.Time
	Owed money.Money
}

// Past returns what was owed on accounts together at the end of each of the last months and today, at
// today's exchange rates. It starts with the first month that has an entry on one of them; without
// entries there is only today. Every account needs a balance and an exchange rate.
func (d *Debts) Past(accounts []domain.Account, months int) ([]DayOwed, error) {
	var rows []domain.Transaction
	start := d.Today
	for _, account := range accounts {
		for _, row := range d.rows[account.ID] {
			if row.AccountID != account.ID {
				continue
			}
			rows = append(rows, row)
			if row.Date.Before(start) {
				start = row.Date
			}
		}
	}
	var out []DayOwed
	for back := months; back >= 0; back-- {
		day := d.Today
		if back > 0 {
			if day = time.Date(d.Today.Year(), d.Today.Month()-time.Month(back-1), 0, 0, 0, 0, 0, time.UTC); day.Before(start) {
				continue
			}
		}
		stored, err := ledger.BalancesThrough(accounts, rows, day)
		if err != nil {
			return nil, err
		}
		sum := money.Zero(d.Rates.Base)
		for _, account := range accounts {
			owed := money.New(max(0, -reconcile.Stated(stored[account.ID].Amount, reconcile.ConventionFor(account))), account.Currency)
			if owed, err = d.Rates.Convert(owed, d.Rates.Base); err != nil {
				return nil, err
			}
			if sum, err = sum.Add(owed); err != nil {
				return nil, err
			}
		}
		out = append(out, DayOwed{Day: day, Owed: sum})
	}
	return out, nil
}

// AddTo adds an amount in any currency to a total in the base currency, or its currency to those
// without an exchange rate.
func (d *Debts) AddTo(total *kernel.Total, amount money.Money) error {
	converted, err := d.Rates.Convert(amount, d.Rates.Base)
	if errors.Is(err, currency.ErrUnknownRate) || errors.Is(err, currency.ErrInvalidRate) {
		if at, found := slices.BinarySearch(total.Missing, amount.Currency); !found {
			total.Missing = slices.Insert(total.Missing, at, amount.Currency)
		}
		return nil
	}
	if err == nil {
		total.Amount, err = total.Amount.Add(converted)
	}
	return err
}
