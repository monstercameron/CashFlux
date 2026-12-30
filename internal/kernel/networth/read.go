// SPDX-License-Identifier: MIT

package networth

import (
	"cmp"
	"slices"
	"time"

	"github.com/monstercameron/CashFlux/internal/cashflow"
	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/freshness"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernelread"
	"github.com/monstercameron/CashFlux/internal/money"
)

const (
	// typicalMonths is how many whole months an average month is taken from.
	typicalMonths = 3
	// mostPoints is how many months the history shows before it starts to skip some.
	mostPoints = 36
)

// facts are the records behind one report.
type facts struct {
	now, today time.Time
	view       View
	rates      currency.Rates
	windows    freshness.Windows
	// accounts are those in use, rated those of them with an exchange rate.
	accounts, rated []domain.Account
	transactions    []domain.Transaction
	links           []domain.TxnLink
	// household are the accounts in use of everybody, and spent the transactions of the accounts in the view,
	// also of archived ones.
	household []domain.Account
	spent     []domain.Transaction
	member    string
	members   []MemberChoice
	onCards   cashflow.Cards
}

func read(r kernel.Reader, now time.Time, view View) (*facts, error) {
	settings, err := kernel.Settings(r)
	if err != nil {
		return nil, err
	}
	f := &facts{
		now: now, today: dateutil.DayStart(now), view: view,
		rates: kernelread.Rates(settings), windows: kernelread.FreshnessWindows(settings),
	}
	if err := f.people(r); err != nil {
		return nil, err
	}
	accounts, err := kernelread.Accounts(r)
	if err != nil {
		return nil, err
	}
	inView := make(map[string]bool, len(accounts))
	for _, account := range accounts {
		inView[account.ID] = account.InViewOf(f.view.MemberID)
		if account.Archived {
			continue
		}
		f.household = append(f.household, account)
		if !inView[account.ID] {
			continue
		}
		f.accounts = append(f.accounts, account)
		if f.rates.Has(account.Currency) {
			f.rated = append(f.rated, account)
		}
	}
	if f.transactions, err = kernel.List(r, kernel.Transactions); err != nil {
		return nil, err
	}
	f.spent = f.transactions
	if f.view.MemberID != "" {
		f.spent = slices.DeleteFunc(slices.Clone(f.transactions), func(t domain.Transaction) bool { return !inView[t.AccountID] })
	}
	if f.onCards, err = kernelread.OnCards(r, kernelread.GivenLater(r, now)); err != nil {
		return nil, err
	}
	f.links, err = kernel.List(r, kernel.TxnLinks)
	return f, err
}

// people lists the members and finds the one of the view. Somebody who is gone is nobody, so everybody's
// accounts are shown.
func (f *facts) people(r kernel.Reader) error {
	members, err := kernel.List(r, kernel.Members)
	if err != nil {
		return err
	}
	asked := f.view.MemberID
	f.view.MemberID = ""
	for _, m := range members {
		f.members = append(f.members, MemberChoice{ID: m.ID, Name: m.Name})
		if m.ID == asked {
			f.view.MemberID, f.member = m.ID, m.Name
		}
	}
	slices.SortFunc(f.members, func(a, b MemberChoice) int { return cmp.Or(cmp.Compare(a.Name, b.Name), cmp.Compare(a.ID, b.ID)) })
	return nil
}

func (f *facts) base(amount int64) money.Money { return money.New(amount, f.rates.Base) }
