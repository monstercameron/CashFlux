// SPDX-License-Identifier: MIT

package dashboard

import (
	"context"
	"strconv"
	"time"

	"github.com/monstercameron/CashFlux/internal/attribution"
	"github.com/monstercameron/CashFlux/internal/balancesheet"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernelread"
	"github.com/monstercameron/CashFlux/internal/ledger"
	"github.com/monstercameron/CashFlux/internal/money"
)

// absence is how long the dashboard must stay closed before opening it counts as a new visit.
const absence = 45 * time.Minute

// sameVisit is how soon after the last record coming back needs no new one. What changed is told by day,
// so the exact minute says nothing, while every record is saved to disk and makes other pages work
// their figures out again.
const sameVisit = 5 * time.Minute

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

// ChangeKind says what moved. The comment names the fields that are set besides Amount, Up and
// Evidence.
type ChangeKind string

const (
	// ChangeWorth is net worth: Flow and Balances.
	ChangeWorth ChangeKind = "worth"
	// ChangeAccount is the account that moved most: AccountID, Account, Flow and Balances.
	ChangeAccount ChangeKind = "account"
	// ChangeCategory is the category most was spent in: CategoryID and Category.
	ChangeCategory ChangeKind = "category"
	// ChangeIncome is money that came in.
	ChangeIncome ChangeKind = "income"
	// ChangeLarge is one large payment: Payee.
	ChangeLarge ChangeKind = "large"
	// ChangePayee is a first payment to somebody: Payee. Count is how many payees were new.
	ChangePayee ChangeKind = "payee"
)

// Change is one thing that moved. Amounts are in the household's currency.
type Change struct {
	Kind ChangeKind
	// Amount is not negative. Up says whether the household has more for it, and is false for net
	// worth that stayed the same.
	Amount             money.Money
	Up                 bool
	AccountID, Account string
	// Category is empty for spending without a category.
	CategoryID, Category string
	Payee                string
	Count                int
	// Flow is what money in and out did, and Balances what balance updates and everything else did.
	// Both can be negative.
	Flow, Balances money.Money
	Evidence       []Evidence
}

// Evidence is a transaction behind a change.
type Evidence struct {
	Day    time.Time
	Label  string
	Amount money.Money
}

// WhatChanged explains what moved since the previous visit.
func (s service) WhatChanged(ctx context.Context, view ChangesView) (Changes, error) {
	found, err := s.OldWhatChanged(ctx, view)
	if err != nil {
		return Changes{}, err
	}
	out := Changes{Since: found.Since, Missing: found.Missing}
	for _, item := range found.Items {
		change, err := newChange(item)
		if err != nil {
			return Changes{}, err
		}
		out.Items = append(out.Items, change)
	}
	return out, nil
}

var changeKinds = map[attribution.Kind]ChangeKind{
	attribution.KindNetWorth: ChangeWorth, attribution.KindAccount: ChangeAccount, attribution.KindCategory: ChangeCategory,
	attribution.KindIncome: ChangeIncome, attribution.KindLargeTxn: ChangeLarge, attribution.KindNewPayee: ChangePayee,
}

func newChange(item OldChange) (Change, error) {
	currency := item.Amount.Currency
	out := Change{
		Kind: changeKinds[item.Kind], AccountID: item.AccountID, Account: item.AccountName, CategoryID: item.CategoryID,
		Category: item.Category, Payee: item.Payee, Count: item.Count, Evidence: item.Evidence,
		Flow: money.Zero(currency), Balances: money.Zero(currency),
	}
	way, amount, err := compare(money.Zero(currency), item.Amount)
	if err != nil {
		return Change{}, err
	}
	out.Up, out.Amount = way == More, amount
	for _, part := range item.Parts {
		side := &out.Balances
		switch part.Kind {
		case attribution.PartFlow, attribution.PartIncome, attribution.PartSpending:
			side = &out.Flow
		}
		if *side, err = side.Add(money.New(part.AmountMinor, currency)); err != nil {
			return Change{}, err
		}
	}
	return out, nil
}

// OldWhatChanged is WhatChanged as the old screen words it.
func (s service) OldWhatChanged(ctx context.Context, view ChangesView) (OldChanges, error) {
	today := s.k.Today()
	return kernel.Query(ctx, s.k, func(r kernel.Reader) (OldChanges, error) {
		since, err := moment(r, keyVisitBaseline)
		if err != nil || since.IsZero() {
			return OldChanges{}, err
		}
		since = since.In(s.k.Now().Location()) // moment: of the last visit
		return changes(r, view, since, today)
	})
}

// changes compares the end of the day of the previous visit with the end of today. Transactions
// carry a day and no time, so what was entered for the day of the visit is taken as seen.
func changes(r kernel.Reader, view ChangesView, since, today time.Time) (OldChanges, error) {
	settings, err := kernel.Settings(r)
	if err != nil {
		return OldChanges{}, err
	}
	f := &facts{r: r, rates: kernelread.Rates(settings)}
	if err := f.records(); err != nil {
		return OldChanges{}, err
	}
	from := dateutil.DayStart(since).AddDate(0, 0, 1)
	accounts, transactions, missing, err := f.comparable(from, today)
	if err != nil {
		return OldChanges{}, err
	}
	report, err := attribution.Compute(attribution.Input{
		Accounts: accounts, Txns: transactions, Rates: f.rates,
		Since: from, Until: today.AddDate(0, 0, 1),
		IsAdjustment: ledger.StatedBalances(view.Adjustment),
	})
	if err != nil {
		return OldChanges{}, err
	}
	byID := map[string]*domain.Transaction{} // those behind the changes
	for _, item := range report.Items {
		for _, id := range item.TxnIDs {
			byID[id] = nil
		}
	}
	for i := range transactions {
		if _, asked := byID[transactions[i].ID]; asked {
			byID[transactions[i].ID] = &transactions[i]
		}
	}
	out := OldChanges{Since: since, Missing: missing}
	for _, item := range report.Items {
		change := OldChange{Item: item, Amount: money.New(item.AmountMinor, f.rates.Base), Category: f.categoryName(item.CategoryID)}
		for _, id := range item.TxnIDs {
			txn := byID[id]
			amount, err := f.rates.Convert(txn.Amount, f.rates.Base)
			if err != nil {
				return OldChanges{}, err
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

// comparable leaves out accounts and transactions without an exchange rate, and names the currencies in which
// there was money, or which came in or went out, from one day to another.
func (f *facts) comparable(from, to time.Time) ([]domain.Account, []domain.Transaction, []string, error) {
	held, err := balancesheet.MissingDuring(f.household, f.all, from, to, f.rates)
	if err != nil {
		return nil, nil, nil, err
	}
	_, moved := ledger.ConvertibleBetween(f.all, f.rates, from, to.AddDate(0, 0, 1))
	rated := map[string]bool{}
	transactions := make([]domain.Transaction, 0, len(f.all))
	for i := range f.all {
		code := f.all[i].Amount.Currency
		has, asked := rated[code]
		if !asked {
			has = f.rates.Has(code)
			rated[code] = has
		}
		if has {
			transactions = append(transactions, f.all[i])
		}
	}
	return ledger.Convertible(f.household, f.rates), transactions, union(held, moved), nil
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
		if err := takeOver(tx); err != nil {
			return err
		}
		last, err := moment(tx, keyVisitLast)
		if err != nil {
			return err
		}
		now := tx.Now()
		since := now.Sub(last)
		lastDay := dateutil.DayStart(last.In(now.Location())) // moment: a visit is a point in time, not a stored day
		if !last.IsZero() && since >= 0 && since < sameVisit && lastDay.Equal(dateutil.DayStart(now)) {
			return nil
		}
		if !last.IsZero() && since >= absence {
			if err := remember(tx, keyVisitBaseline, last); err != nil {
				return err
			}
		}
		return remember(tx, keyVisitLast, now)
	}})
}

func (s service) CaughtUp(ctx context.Context) (kernel.Receipt, error) {
	return s.k.Do(ctx, kernel.Command{Name: "dashboard.caughtUp", Needs: kernel.EditOwn, Plan: func(tx *kernel.Tx) error {
		return remember(tx, keyVisitBaseline, tx.Now())
	}})
}
