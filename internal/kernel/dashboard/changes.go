// SPDX-License-Identifier: MIT

package dashboard

import (
	"context"
	"maps"
	"slices"
	"strconv"
	"time"

	"github.com/monstercameron/CashFlux/internal/attribution"
	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/money"
)

// absence is how long the dashboard must stay closed before opening it counts as a new visit.
const absence = 45 * time.Minute

// ChangesView is what WhatChanged needs to know about the page.
type ChangesView struct {
	// Adjustment is the description the app gives to balance corrections, in the person's language.
	Adjustment string
}

// Changes is what moved since the previous visit, up to and including today.
type Changes struct {
	// Since is the moment of the previous visit. It is zero before there is one.
	Since time.Time
	// Items are the most important changes, net worth first.
	Items []Change
	// Missing lists the currencies left out for lack of an exchange rate.
	Missing []string
}

// Change is one thing that moved. Amounts are in the household's currency.
type Change struct {
	attribution.Item
	Amount money.Money
	// Category is empty for spending without a category.
	Category string
	Evidence []Evidence
}

// Evidence is a transaction behind a change.
type Evidence struct {
	Day    time.Time
	Label  string
	Amount money.Money
}

func (s service) WhatChanged(ctx context.Context, view ChangesView) (Changes, error) {
	today := s.k.Today()
	return kernel.Query(ctx, s.k, func(r kernel.Reader) (Changes, error) {
		since, err := moment(r, keyVisitBaseline)
		if err != nil || since.IsZero() {
			return Changes{}, err
		}
		return changes(r, view, since.In(s.k.Now().Location()), today)
	})
}

// changes compares the end of the day of the previous visit with the end of today. Transactions
// carry a day and no time, so what was entered for the day of the visit is taken as seen.
func changes(r kernel.Reader, view ChangesView, since, today time.Time) (Changes, error) {
	settings, err := kernel.Settings(r)
	if err != nil {
		return Changes{}, err
	}
	f := &facts{r: r, rates: currency.Rates{Base: settings.BaseCurrency, Rates: settings.FXRates}}
	if err := f.records(); err != nil {
		return Changes{}, err
	}
	accounts, transactions, missing := f.comparable()
	report, err := attribution.Compute(attribution.Input{
		Accounts: accounts, Txns: transactions, Rates: f.rates,
		Since: dateutil.DayStart(since).AddDate(0, 0, 1), Until: today.AddDate(0, 0, 1),
		IsAdjustment: func(txn domain.Transaction) bool {
			return txn.Source == domain.TxnSourceManual && txn.Desc == view.Adjustment
		},
	})
	if err != nil {
		return Changes{}, err
	}
	byID := make(map[string]domain.Transaction, len(transactions))
	for _, txn := range transactions {
		byID[txn.ID] = txn
	}
	out := Changes{Since: since, Missing: missing}
	for _, item := range report.Items {
		change := Change{Item: item, Amount: money.New(item.AmountMinor, f.rates.Base), Category: f.categoryName(item.CategoryID)}
		for _, id := range item.TxnIDs {
			txn := byID[id]
			amount, err := f.rates.Convert(txn.Amount, f.rates.Base)
			if err != nil {
				return Changes{}, err
			}
			label := txn.Payee
			if label == "" {
				label = txn.Desc
			}
			change.Evidence = append(change.Evidence, Evidence{Day: txn.Date, Label: label, Amount: amount})
		}
		out.Items = append(out.Items, change)
	}
	return out, nil
}

// comparable leaves out accounts and transactions without an exchange rate.
func (f *facts) comparable() ([]domain.Account, []domain.Transaction, []string) {
	accounts, missing := f.convertible(f.household)
	without := map[string]bool{}
	for _, code := range missing {
		without[code] = true
	}
	transactions := make([]domain.Transaction, 0, len(f.all))
	for _, txn := range f.all {
		if f.hasRate(txn.Amount.Currency) {
			transactions = append(transactions, txn)
		} else {
			without[txn.Amount.Currency] = true
		}
	}
	return accounts, transactions, slices.Sorted(maps.Keys(without))
}

// moment reads a remembered moment, stored as seconds. It is zero when there is none.
func moment(r kernel.Reader, key string) (time.Time, error) {
	raw, _, err := kernel.Value(r, kernel.Values, key)
	if err != nil {
		return time.Time{}, err
	}
	seconds, err := strconv.ParseInt(raw, 10, 64)
	if err != nil || seconds <= 0 {
		return time.Time{}, nil
	}
	return time.Unix(seconds, 0), nil
}

func remember(tx *kernel.Tx, key string, at time.Time) error {
	return kernel.SetValue(tx, kernel.Values, key, strconv.FormatInt(at.Unix(), 10))
}

func (s service) Visit(ctx context.Context) (kernel.Receipt, error) {
	return s.k.Do(ctx, kernel.Command{Name: "dashboard.visit", Needs: kernel.EditOwn, Plan: func(tx *kernel.Tx) error {
		last, err := moment(tx, keyVisitLast)
		if err != nil {
			return err
		}
		if !last.IsZero() && tx.Now().Sub(last) >= absence {
			if err := remember(tx, keyVisitBaseline, last); err != nil {
				return err
			}
		}
		return remember(tx, keyVisitLast, tx.Now())
	}})
}

func (s service) CaughtUp(ctx context.Context) (kernel.Receipt, error) {
	return s.k.Do(ctx, kernel.Command{Name: "dashboard.caughtUp", Needs: kernel.EditOwn, Plan: func(tx *kernel.Tx) error {
		return remember(tx, keyVisitBaseline, tx.Now())
	}})
}
