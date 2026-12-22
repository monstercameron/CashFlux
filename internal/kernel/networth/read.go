// SPDX-License-Identifier: MIT

package networth

import (
	"time"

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
	accounts, err := kernel.List(r, kernel.Accounts)
	if err != nil {
		return nil, err
	}
	for _, account := range accounts {
		if account.Archived {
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
	f.links, err = kernel.List(r, kernel.TxnLinks)
	return f, err
}

func (f *facts) base(amount int64) money.Money { return money.New(amount, f.rates.Base) }
