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
	"github.com/monstercameron/CashFlux/internal/goalplan"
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
	dues        dues.Book
	sweeps      Sweeps
	cachedPasts map[string][]DayBalance
	cachedShort map[string]Concern
	cachedRooms map[string]goalplan.Room
}

// readBooks loads every record needed by queries that inspect live transactions or dues directly.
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
	all := slices.Clone(b.accountList)
	slices.SortFunc(all, func(x, y domain.Account) int {
		return cmp.Or(cmp.Compare(strings.ToLower(x.Name), strings.ToLower(y.Name)), cmp.Compare(x.ID, y.ID))
	})
	// The error is about the first account that could not be worked out. All of those are missing
	// from the map, and shown as unknown.
	b.stored, _ = ledger.BalancesThrough(all, b.transactions, b.today)
	b.split(all)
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
	slices.SortFunc(b.groups, inOrder)
	b.banks = domain.InstitutionByID(banks)
	if b.dues, err = b.readDues(); err != nil {
		return nil, err
	}
	rules, err := kernel.List(r, kernel.SweepRules)
	if err == nil {
		b.sweeps = suggest(rules, b.holdings, b.today)
	}
	return b, err
}

// entriesOf copies the transactions of one account. It counts them first: a transaction is large, and a list with room
// for those of all accounts takes megabytes.
func ownEntries(accountID string, all []domain.Transaction) []domain.Transaction {
	count := 0
	for i := range all {
		if all[i].AccountID == accountID {
			count++
		}
	}
	out := make([]domain.Transaction, 0, count)
	for i := range all {
		if all[i].AccountID == accountID {
			out = append(out, all[i])
		}
	}
	return out
}

// split tells the accounts in use from those that were put away.
func (b *books) split(list []domain.Account) {
	for _, account := range list {
		if account.Archived {
			b.away = append(b.away, account)
		} else {
			b.inUse = append(b.inUse, account)
		}
	}
}

// readDues is dues.Read for somebody who has the accounts and the transactions already.
func (b *books) readDues() (dues.Book, error) {
	items, err := kernelread.Recurring(b.r)
	if err != nil {
		return dues.Book{}, err
	}
	debts, err := kernelread.ReadDebtsShared(b.r, b.now, b.accountList, b.transactions, items)
	if err != nil {
		return dues.Book{}, err
	}
	return dues.ReadFromDebts(b.r, b.now, debts)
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
