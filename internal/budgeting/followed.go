// SPDX-License-Identifier: MIT

package budgeting

import (
	"fmt"
	"time"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
)

// Followed keeps what was found out about the periods of budgets. A page can look at many days, and each of them asks about all
// periods before it: with this in its ViewInput they are gone through once. It is for one caller at a time, and it begins anew when it
// is asked about other entries, accounts, bills, rates or another moment.
type Followed struct {
	entries  []domain.Transaction
	rawTxns  []domain.Transaction
	accounts []domain.Account
	bills    []domain.Recurring
	rates    currency.Rates
	period   ViewPeriod
	trails   trails
	paid     map[string]money.Money
	spans    map[PeriodSpan][]domain.Transaction
}

// knows reports whether the entries and accounts are those that it keeps something about. The entries it keeps have the owners
// of their accounts already.
func (f *Followed) knows(entries []domain.Transaction, accounts []domain.Account) bool {
	return f != nil && f.paid != nil && sameRows(f.entries, entries) && sameRows(f.accounts, accounts)
}

// follows returns the figures with something that keeps what is found out about just these.
func (in ViewInput) follows() ViewInput {
	entries := in.Transactions
	if in.Ledger != nil {
		entries = *in.Ledger
	}
	period := ViewPeriod{Now: in.Period.Now, WeekStart: in.Period.WeekStart, PayCycleAnchor: in.Period.PayCycleAnchor}
	if f := in.Followed; f.knows(entries, in.Accounts) && sameRows(f.rawTxns, in.Transactions) && sameRows(f.bills, in.Recurring) &&
		f.period == period && f.rates.Base == in.Rates.Base && fmt.Sprint(f.rates.Rates) == fmt.Sprint(in.Rates.Rates) && len(f.rates.Past) == len(in.Rates.Past) {
		return in
	}
	fresh := Followed{
		entries:  entries,
		rawTxns:  in.Transactions,
		accounts: in.Accounts,
		bills:    in.Recurring,
		rates:    in.Rates,
		period:   period,
		trails:   trails{byKey: map[string]*interestTrail{}},
		paid:     map[string]money.Money{},
		spans:    map[PeriodSpan][]domain.Transaction{},
	}
	if in.Followed == nil {
		in.Followed = &fresh
	} else {
		*in.Followed = fresh
	}
	return in
}

// sameRows reports whether two lists are the same rows in the same place.
func sameRows[T any](a, b []T) bool {
	return len(a) == len(b) && (len(a) == 0 || &a[0] == &b[0])
}

// paidByTransfer is PaidByTransferWithAccounts for one period of a budget, which is worked out once.
func (f *Followed) paidByTransfer(b domain.Budget, start time.Time, find func() (money.Money, error)) (money.Money, error) {
	key := fmt.Sprintf("%s\n%+v", start.Format(time.DateOnly), b)
	if paid, known := f.paid[key]; known {
		return paid, nil
	}
	paid, err := find()
	if err == nil {
		f.paid[key] = paid
	}
	return paid, err
}
