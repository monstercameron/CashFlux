// SPDX-License-Identifier: MIT

package accounts

import (
	"cmp"
	"slices"
	"strings"
	"time"

	"github.com/monstercameron/CashFlux/internal/accountkind"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/freshness"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernelread"
	"github.com/monstercameron/CashFlux/internal/kernelread/dues"
	"github.com/monstercameron/CashFlux/internal/ledger"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/reconcile"
	"github.com/monstercameron/CashFlux/internal/transfer"
)

// books is everything the pages of accounts are worked out from.
type books struct {
	holdings
	r kernel.Reader
	// now is this moment, and today its day as transactions store one.
	now, today time.Time
	// inUse are the accounts that are not archived, away the others, in the order of their names.
	inUse, away []domain.Account
	groups      []domain.AccountGroup
	banks       map[string]domain.Institution
	members     []domain.Member
	windows     freshness.Windows
	// dues is everything that is to come.
	dues   dues.Book
	sweeps Sweeps
}

// readCheckBooks loads only what Checks needs (no dues, no sweep suggestions, no sparklines).
func readCheckBooks(r kernel.Reader, now, today time.Time) (*books, error) {
	b := &books{r: r, now: now, today: today}
	settings, err := kernel.Settings(r)
	if err != nil {
		return nil, err
	}
	b.windows = kernelread.FreshnessWindows(settings)
	b.rates = kernelread.Rates(settings)
	var accountsList []domain.Account
	if err := load(r, kernel.Accounts, &accountsList); err != nil {
		return nil, err
	}
	b.accounts = make(map[string]domain.Account, len(accountsList))
	for _, a := range accountsList {
		b.accounts[a.ID] = a
	}
	if err := load(r, kernel.Transactions, &b.transactions); err != nil {
		return nil, err
	}
	slices.SortFunc(accountsList, func(x, y domain.Account) int {
		return cmp.Or(cmp.Compare(strings.ToLower(x.Name), strings.ToLower(y.Name)), cmp.Compare(x.ID, y.ID))
	})
	b.stored, _ = ledger.BalancesThrough(accountsList, b.transactions, b.today)
	for _, account := range accountsList {
		if account.Archived {
			b.away = append(b.away, account)
		} else {
			b.inUse = append(b.inUse, account)
		}
	}
	var banks []domain.Institution
	for _, read := range []func() error{
		func() error { return load(r, kernel.Institutions, &banks) },
		func() error { return load(r, kernel.Members, &b.members) },
	} {
		if err := read(); err != nil {
			return nil, err
		}
	}
	b.banks = domain.InstitutionByID(banks)
	return b, nil
}

func readBooks(r kernel.Reader, now, today time.Time) (*books, error) {
	b := &books{r: r, now: now, today: today}
	settings, err := kernel.Settings(r)
	if err != nil {
		return nil, err
	}
	b.windows = kernelread.FreshnessWindows(settings)
	if b.holdings, err = readHoldings(r, b.today); err != nil {
		return nil, err
	}
	var all []domain.Account
	for _, account := range b.accounts {
		all = append(all, account)
	}
	slices.SortFunc(all, func(x, y domain.Account) int {
		return cmp.Or(cmp.Compare(strings.ToLower(x.Name), strings.ToLower(y.Name)), cmp.Compare(x.ID, y.ID))
	})
	// The error is about the first account that could not be worked out. All of those are missing
	// from the map, and shown as unknown.
	b.stored, _ = ledger.BalancesThrough(all, b.transactions, b.today)
	for _, account := range all {
		if account.Archived {
			b.away = append(b.away, account)
		} else {
			b.inUse = append(b.inUse, account)
		}
	}
	var banks []domain.Institution
	for _, read := range []func() error{
		func() error { return load(r, kernel.AccountGroups, &b.groups) },
		func() error { return load(r, kernel.Institutions, &banks) },
		func() error { return load(r, kernel.Members, &b.members) },
	} {
		if err := read(); err != nil {
			return nil, err
		}
	}
	slices.SortFunc(b.groups, func(x, y domain.AccountGroup) int {
		return cmp.Or(cmp.Compare(x.Order, y.Order), cmp.Compare(x.Name, y.Name), cmp.Compare(x.ID, y.ID))
	})
	b.banks = domain.InstitutionByID(banks)
	if b.dues, err = readDues(r, now, b.transactions); err != nil {
		return nil, err
	}
	rules, err := kernel.List(r, kernel.SweepRules)
	if err == nil {
		b.sweeps = suggest(rules, b.holdings, b.today)
	}
	return b, err
}

// readDues is dues.Read for somebody who has the transactions already.
func readDues(r kernel.Reader, now time.Time, transactions []domain.Transaction) (dues.Book, error) {
	accounts, err := kernel.List(r, kernel.Accounts)
	if err != nil {
		return dues.Book{}, err
	}
	items, err := kernelread.Recurring(r)
	if err != nil {
		return dues.Book{}, err
	}
	debts, err := kernelread.ReadDebtsShared(r, now, accounts, transactions, items)
	if err != nil {
		return dues.Book{}, err
	}
	return dues.ReadFromDebts(r, now, debts)
}

// stated returns what an account holds today as a person reads it: money owed is negative.
func (b *books) stated(account domain.Account) (money.Money, bool) {
	stored, ok := b.stored[account.ID]
	if !ok {
		return money.Money{}, false
	}
	return money.New(b.read(account, stored.Amount), account.Currency), true
}

// read turns a booked amount of an account into what a person reads: money owed is negative.
func (b *books) read(account domain.Account, stored int64) int64 {
	return reconcile.Stated(stored, reconcile.ConventionFor(account))
}

// listed turns a booked balance of an account into the amount on its side of the page, where what a
// debt owes is positive.
func (b *books) listed(account domain.Account, stored int64) (money.Money, error) {
	amount := money.New(b.read(account, stored), account.Currency)
	if account.IsLiability() {
		return amount.NegChecked()
	}
	return amount, nil
}

// canTransfer reports whether there are two accounts to move money between.
func (b *books) canTransfer() bool {
	usable := 0
	for _, account := range b.inUse {
		if transfer.CanReceive(account) {
			usable++
		}
	}
	return usable > 1
}

// inBase converts an amount for comparing it with others.
func (b *books) inBase(amount money.Money) (money.Money, bool) {
	converted, err := b.rates.Convert(amount, b.rates.Base)
	return converted, err == nil
}

func (b *books) bank(account domain.Account) string {
	if bank, ok := b.banks[account.InstitutionID]; ok {
		return bank.CleanName()
	}
	return strings.TrimSpace(account.Institution)
}

func (b *books) owner(account domain.Account) string {
	for _, m := range b.members {
		if m.ID == account.OwnerID {
			return m.Name
		}
	}
	return ""
}

// checked is the day the balance was last confirmed, as the household's calendar has it.
func (b *books) checked(account domain.Account) time.Time {
	return dateutil.RecordedDay(account.BalanceAsOf, b.now)
}

func (b *books) old(account domain.Account) bool {
	return accountkind.Confirmable(account) && freshness.IsStale(account, b.windows, b.now)
}

// valued reports whether somebody has to say what an account is worth, because nothing is paid in
// or out.
func valued(kind accountkind.Kind) bool {
	return kind == accountkind.Invested || kind == accountkind.Property
}
