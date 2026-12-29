// SPDX-License-Identifier: MIT

package kernelread

import (
	"cmp"
	"fmt"
	"math"
	"slices"
	"strings"
	"sync"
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

	windows      freshness.Windows
	rowsMu       sync.Mutex
	rows         map[string][]domain.Transaction
	rowsIdx      map[string][]int
	stored       map[string]money.Money
	balances     map[string]money.Money
	balancesErr  error
	bills        repay.Household
	dueDates     DueDates
	links        []domain.TxnLink
	transactions []domain.Transaction
	accounts     []domain.Account
	items        []domain.Recurring
	given        func() (map[string]repay.Given, error)
}

// ReadDebts loads them. now is the kernel's clock.
func ReadDebts(r kernel.Reader, now time.Time) (*Debts, error) {
	return readDebts(r, now, nil, nil, nil, false)
}

// ReadDebtsShared builds Debts reusing already-loaded accounts, transactions, and recurring items
// so callers that loaded them (such as health after kernelread.Budgets) do not clone those tables again. Items that were
// removed, which budgets count in months that are over, are left out here as in ReadDebts.
func ReadDebtsShared(r kernel.Reader, now time.Time, accounts []domain.Account, transactions []domain.Transaction, items []domain.Recurring) (*Debts, error) {
	return readDebts(r, now, accounts, transactions, items, true)
}

func readDebts(r kernel.Reader, now time.Time, accounts []domain.Account, all []domain.Transaction, items []domain.Recurring, shared bool) (*Debts, error) {
	d := &Debts{Now: now, Today: dateutil.CalendarDayUTC(now), rows: map[string][]domain.Transaction{}}
	household, err := kernel.Settings(r)
	if err != nil {
		return nil, err
	}
	d.Rates, d.windows = Rates(household), FreshnessWindows(household)
	if !shared {
		if accounts, err = Accounts(r); err != nil {
			return nil, err
		}
	}
	d.accounts = accounts
	for _, account := range accounts {
		if !account.Archived {
			d.InUse = append(d.InUse, account)
		}
	}
	slices.SortFunc(d.InUse, func(x, y domain.Account) int {
		return cmp.Or(cmp.Compare(strings.ToLower(x.Name), strings.ToLower(y.Name)), cmp.Compare(x.ID, y.ID))
	})
	if !shared {
		if all, err = kernel.List(r, kernel.Transactions); err != nil {
			return nil, err
		}
	}
	if err := kernel.Turn(r); err != nil {
		return nil, err
	}
	d.transactions = all
	// The error is about the first account that could not be worked out; all of those are missing.
	d.balances, d.balancesErr = ledger.BalancesThrough(accounts, all, d.Today)
	d.stored = make(map[string]money.Money, len(d.InUse))
	for _, account := range d.InUse {
		if balance, ok := d.balances[account.ID]; ok {
			d.stored[account.ID] = balance
		}
	}
	d.bills = repay.Household{Rows: d.Rows, Stated: d.Stated, Today: d.Today, Now: now, Rates: d.Rates}
	links, err := kernel.List(r, kernel.TxnLinks)
	if err != nil {
		return nil, err
	}
	d.links, d.bills.Refunds = links, repay.Refunds(links)
	categories, err := kernel.List(r, kernel.Categories)
	if err != nil {
		return nil, err
	}
	d.bills.Categories = make(map[string]string, len(categories))
	for _, c := range categories {
		d.bills.Categories[c.ID] = c.Name
	}
	if !shared {
		if items, err = Recurring(r); err != nil {
			return nil, err
		}
	} else {
		items = slices.DeleteFunc(slices.Clone(items), func(item domain.Recurring) bool { return !item.RemovedOn.IsZero() })
	}
	d.bills.Accounts, d.bills.Lent = repay.WithBills(d.InUse, items, d.Rates)
	d.bills.Items = items
	d.bills.Past.Accounts = d.InUse
	if d.bills.Past.Removed, err = removedBills(r); err != nil {
		return nil, err
	}
	d.items = items
	d.bills.TakenBack = takenBack(r)
	if d.dueDates, err = readDueDatesWithLinks(r, links); err != nil {
		return nil, err
	}
	d.bills.Dealt = d.dueDates.Settled
	d.bills.DealtOn = func(billID string, due time.Time) (time.Time, error) { return d.dueDates.SettledOn(billID, due, now) }
	d.bills.ByHand = func(billID string, due time.Time) bool {
		at, marked := d.dueDates.Marked[domain.OccurrenceKey(billID, due)]
		return marked && !bills.Skipped(at)
	}
	d.bills = d.bills.Remembering()
	d.given = sync.OnceValues(d.bills.Given)
	return d, kernel.Turn(r)
}

// Payable returns the household bill tracker built during ReadDebts.
func (d *Debts) Payable() repay.Household { return d.bills }

// PayableWith returns a fresh household bill tracker reusing d's immutable ledger data with the
// provided dueDates, clock, and takenBack lookup so a cached Debts never retains a closed Reader.
func (d *Debts) PayableWith(dueDates DueDates, now time.Time, takenBack func(itemID string, due time.Time) (bool, error)) repay.Household {
	h := d.bills
	h.Now = now
	h.TakenBack = takenBack
	h.Dealt = dueDates.Settled
	h.DealtOn = func(billID string, due time.Time) (time.Time, error) { return dueDates.SettledOn(billID, due, now) }
	h.ByHand = func(billID string, due time.Time) bool {
		at, marked := dueDates.Marked[domain.OccurrenceKey(billID, due)]
		return marked && !bills.Skipped(at)
	}
	return h.RememberingWith(d.bills)
}

// TakenBackSnapshot reads History once so a cached dues.Book never retains a closed query Reader.
func TakenBackSnapshot(r kernel.Reader) (func(itemID string, due time.Time) (bool, error), error) {
	entries, err := kernel.List(r, kernel.History)
	if err != nil {
		return nil, err
	}
	loaded := make(map[string]bool)
	for _, entry := range entries {
		for _, change := range entry.Changes {
			if change.Added() && change.Table == valuesTable {
				loaded[change.ID] = true
			}
		}
	}
	return func(itemID string, due time.Time) (bool, error) {
		return loaded[bills.BookedKey(itemID, due)], nil
	}, nil
}

// Given returns what each transfer to a debt did for the bills of the household, for budgets: see repay.Household.Given.
func (d *Debts) Given() (map[string]repay.Given, error) { return d.given() }

// SharedLists returns the already-loaded accounts, recurring items, transactions, and due dates so
// callers such as dues.Read do not clone every table a second time.
func (d *Debts) SharedLists() (DueDates, []domain.Account, []domain.Recurring, []domain.Transaction) {
	return d.dueDates, d.accounts, d.items, d.transactions
}

// Balances returns what every account holds at the end of today, as ledger.BalancesThrough does. Nobody
// may change the map.
func (d *Debts) Balances() (map[string]money.Money, error) { return d.balances, d.balancesErr }

// takenBack returns the question whether somebody undid the booking of a due date that is not booked now.
// It reads the history once, and only when somebody asks.
func takenBack(r kernel.Reader) func(itemID string, due time.Time) (bool, error) {
	var mu sync.Mutex
	var before map[string]bool
	return func(itemID string, due time.Time) (bool, error) {
		mu.Lock()
		defer mu.Unlock()
		if before == nil {
			entries, err := kernel.List(r, kernel.History)
			if err != nil {
				return false, err
			}
			loaded := make(map[string]bool)
			for _, entry := range entries {
				for _, change := range entry.Changes {
					if change.Added() && change.Table == valuesTable {
						loaded[change.ID] = true
					}
				}
			}
			before = loaded
		}
		return before[bills.BookedKey(itemID, due)], nil
	}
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
// It indexes d.transactions lazily once so callers querying multiple accounts scan the ledger once.
func (d *Debts) Rows(accountID string) []domain.Transaction {
	d.rowsMu.Lock()
	defer d.rowsMu.Unlock()
	if rows, ok := d.rows[accountID]; ok {
		return rows
	}
	if d.rowsIdx == nil {
		idx := make(map[string][]int, len(d.accounts))
		for i := range d.transactions {
			row := &d.transactions[i]
			idx[row.AccountID] = append(idx[row.AccountID], i)
			if row.BillAccountID != "" && row.BillAccountID != row.AccountID {
				idx[row.BillAccountID] = append(idx[row.BillAccountID], i)
			}
		}
		d.rowsIdx = idx
	}
	positions := d.rowsIdx[accountID]
	if len(positions) == 0 {
		d.rows[accountID] = nil
		return nil
	}
	out := make([]domain.Transaction, len(positions))
	for i, pos := range positions {
		out[i] = d.transactions[pos]
	}
	d.rows[accountID] = out
	return out
}

// PaidEachMonth is what is paid on a debt each month, in its currency: what the bills that stand for its
// payment come to, or else the payment that is saved, by repay.EachMonth. bill is the name of the first of them,
// and empty when they are not what is paid.
func (d *Debts) PaidEachMonth(account domain.Account) (each money.Money, bill string) {
	payers := bills.PayersOf(d.InUse, d.items, d.Rates)
	month, err := payers.EachMonth(account.ID, account.Currency, d.Rates)
	if err != nil {
		return account.MinPayment, "" // without an exchange rate nobody can say what it comes to
	}
	stated, _ := d.Stated(account)
	if month, byBills, err := repay.EachMonth(account, stated, d.Today, month, payers.Covered(account.ID)); err == nil && byBills {
		return month, payers.Covering(account.ID)[0].Label
	}
	return account.MinPayment, ""
}

// asPaid is an account whose payment is what is really paid each month, for its schedule.
func (d *Debts) asPaid(account domain.Account) domain.Account {
	account.MinPayment, _ = d.PaidEachMonth(account)
	return account
}

// next returns the first payment day from today on that is not done, and the day of the month to count from, for a debt
// that no bill asks for.
func (d *Debts) next(account domain.Account) (time.Time, int, error) {
	first, day := repay.Next(account, d.Today)
	if account.DueDayOfMonth <= 0 || dateutil.CalendarDayUTC(account.OriginationDate).After(d.Today) || !bills.NextDue(day, d.Today).Equal(d.Today) {
		return first, day, nil
	}
	done, err := d.Done(account, d.Today)
	if err == nil && !done {
		first = d.Today
	}
	return first, day, err
}

// Unbooked is the interest of the payments on a loan that was never booked since its balance was last
// confirmed (#561). What is owed is that much higher than the balance says. It is zero for a card and
// for a loan without a rate or a balance.
func (d *Debts) Unbooked(account domain.Account) (int64, error) {
	if _, known := d.Stated(account); !known || !account.IsInstallment() {
		return 0, nil
	}
	return repay.NewBook(account, d.Rows(account.ID), d.Now).AskedBy(&d.bills).Missing(d.Today)
}

// Includes is the part of the monthly payment of a loan that pays for something else, or zero.
func Includes(account domain.Account) int64 {
	return repay.Includes(account)
}

// Payments returns the payments of a debt. What somebody marked as paid in Bills counts too.
func (d *Debts) Payments(account domain.Account) (*repay.Payments, error) {
	return d.bills.Payments(account)
}

// Done reports whether nothing is left to pay for a due date of a debt. Whatever shows a payment day,
// of a debt or of a bill, goes by this answer.
func (d *Debts) Done(account domain.Account, due time.Time) (bool, error) {
	return d.bills.Done(account, due)
}

// PaymentIn returns the day of the payment of a debt in a month and what is left of it, as repay.Household.PaymentIn.
func (d *Debts) PaymentIn(account domain.Account, due time.Time) (day time.Time, rest money.Money, kept bool, err error) {
	return d.bills.PaymentIn(account, due)
}

// HasBill reports whether a bill in use pays a debt.
func (d *Debts) HasBill(account domain.Account) bool {
	return account.DueDayOfMonth > 0 && account.MinPayment.Amount > 0
}

// Checked is the day somebody last confirmed the balance of an account, or zero, and old whether that
// is too long ago.
func (d *Debts) Checked(account domain.Account) (day time.Time, old bool) {
	if !account.BalanceAsOf.IsZero() {
		day = dateutil.RecordedDay(account.BalanceAsOf, d.Now)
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
	start := d.Today
	byAccount := make(map[string]int, len(accounts))
	for i, account := range accounts {
		byAccount[account.ID] = i
		for _, row := range d.Rows(account.ID) {
			if row.AccountID == account.ID && row.Date.Before(start) {
				start = row.Date
			}
		}
	}
	var days []time.Time
	for back := months; back >= 0; back-- {
		day := d.Today
		if back > 0 {
			if day = time.Date(d.Today.Year(), d.Today.Month()-time.Month(back-1), 0, 0, 0, 0, 0, time.UTC); day.Before(start) {
				continue
			}
		}
		days = append(days, day)
	}
	// Compute per-account running balances across all cutoffs in a single pass over transactions.
	deltas := make([][]int64, len(accounts))
	for i := range accounts {
		deltas[i] = make([]int64, len(days))
	}
	opening := make([]int64, len(accounts))
	for i, account := range accounts {
		bal := account.OpeningBalance
		if bal.Currency != "" && bal.Currency != account.Currency {
			return nil, fmt.Errorf("ledger: account %s opening balance currency %q != account currency %q", account.ID, bal.Currency, account.Currency)
		}
		opening[i] = bal.Amount
	}
	for i, account := range accounts {
		for _, row := range d.Rows(account.ID) {
			if row.AccountID != account.ID || !ledger.Countable(account, row.Amount) {
				continue
			}
			txDay := dateutil.CalendarDayUTC(row.Date)
			idx, _ := slices.BinarySearchFunc(days, txDay, func(d, target time.Time) int { return d.Compare(target) })
			if idx >= len(days) {
				continue
			}
			var err error
			if deltas[i][idx], err = money.Add(deltas[i][idx], row.Amount.Amount); err != nil {
				return nil, err
			}
		}
	}
	running := slices.Clone(opening)
	out := make([]DayOwed, len(days))
	for j, day := range days {
		sum := money.Zero(d.Rates.Base)
		for i, account := range accounts {
			var err error
			if running[i], err = money.Add(running[i], deltas[i][j]); err != nil {
				return nil, err
			}
			owed := money.New(max(0, -reconcile.Stated(running[i], reconcile.ConventionFor(account))), account.Currency)
			if owed, err = d.Rates.Convert(owed, d.Rates.Base); err != nil {
				return nil, err
			}
			if sum, err = sum.Add(owed); err != nil {
				return nil, err
			}
		}
		out[j] = DayOwed{Day: day, Owed: sum}
	}
	return out, nil
}

// AddTo adds an amount in any currency to a total in the base currency, or its currency to those
// without an exchange rate. Nothing is nothing in every currency, so for zero no rate is missing.
func (d *Debts) AddTo(total *kernel.Total, amount money.Money) error {
	if amount.IsZero() {
		return nil
	}
	converted, err := d.Rates.Convert(amount, d.Rates.Base)
	if currency.NoRate(err) {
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
