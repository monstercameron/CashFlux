// SPDX-License-Identifier: MIT

// Package reportview builds unformatted report models shared by the report
// sections. Its inputs include scope and dates explicitly; no browser state or
// wall clock is read while calculating figures.
package reportview

import (
	"errors"
	"time"

	"github.com/monstercameron/CashFlux/internal/budgeting"
	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/ledger"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/reconcile"
	"github.com/monstercameron/CashFlux/internal/reports"
	"github.com/monstercameron/CashFlux/internal/scope"
)

// Series holds the scoped cash-flow and card series, alongside a distinct
// household flow basis for household-wide position and capacity figures.
type Series struct {
	AccountIDs []string
	Accounts   []domain.Account
	// Transactions are the payments as they were made: balances need them.
	Transactions []domain.Transaction
	// Activity has each refund counted where its purchase was made: income and spending need it.
	Activity       budgeting.NettedLedger
	Flow           reports.PeriodFlow
	MonthFlows     []reports.PeriodFlow
	HouseholdFlows []reports.PeriodFlow
	SavingsRates   []int
	// CardsOwed is what the credit cards owed together at the end of each bucket, in minor units of the
	// base currency. It is empty without cards. CardsLeftOut names the cards without an exchange rate.
	CardsOwed      []int64
	CardsLeftOut   []string
	CardsError     error
	FlowError      error
	HouseholdError error
}

// BuildSeries resolves one account scope for every series. Position figures
// intentionally keep a household flow basis, matching their household cash and
// debt balances. With no active scope this reuses MonthFlows without another
// ledger scan. bounds are consecutive half-open reporting buckets. txns are the
// payments as they were made, activity the same with its refunds counted.
func BuildSeries(accounts []domain.Account, txns []domain.Transaction, activity budgeting.NettedLedger, sc scope.ReportScope, bounds []time.Time, rates currency.Rates) Series {
	ids := scope.ResolveScope(accounts, sc, func(a domain.Account) string { return a.Institution })
	v := Series{AccountIDs: ids, Accounts: scope.ApplyScopeToAccounts(accounts, ids), Transactions: scope.ApplyScopeToTxns(txns, ids), Activity: scope.ApplyScopeToTxns(activity, ids)}
	v.MonthFlows, v.FlowError = reports.IncomeExpenseSeries(v.Activity, bounds, rates)
	if len(bounds) >= 2 {
		v.Flow.Start, v.Flow.End = bounds[0], bounds[len(bounds)-1]
	}
	for _, f := range v.MonthFlows {
		income, err := money.New(v.Flow.Income, rates.Base).Add(money.New(f.Income, rates.Base))
		if err != nil {
			v.FlowError = err
			break
		}
		expense, err := money.New(v.Flow.Expense, rates.Base).Add(money.New(f.Expense, rates.Base))
		if err != nil {
			v.FlowError = err
			break
		}
		v.Flow.Income, v.Flow.Expense = income.Amount, expense.Amount
	}
	if v.FlowError != nil {
		v.Flow.Income, v.Flow.Expense = 0, 0
	}
	v.SavingsRates = reports.SavingsRates(v.MonthFlows)
	v.HouseholdFlows, v.HouseholdError = v.MonthFlows, v.FlowError
	if !sc.IsAll() {
		allIDs := scope.ResolveScope(accounts, scope.ReportScope{}, func(a domain.Account) string { return a.Institution })
		householdTxns := scope.ApplyScopeToTxns(activity, allIDs)
		v.HouseholdFlows, v.HouseholdError = reports.IncomeExpenseSeries(householdTxns, bounds, rates)
	}
	v.CardsOwed, v.CardsLeftOut, v.CardsError = cardsOwed(v.Accounts, v.Transactions, bounds, rates)
	return v
}

// cardsOwed returns what the credit cards in use owed together at each bucket's exclusive end, and the
// names of those that have no exchange rate. A card that was paid too much owes nothing. Accounts and
// transactions must already carry the same report scope.
func cardsOwed(accounts []domain.Account, txns []domain.Transaction, bounds []time.Time, rates currency.Rates) ([]int64, []string, error) {
	var cards []domain.Account
	var leftOut []string
	for _, a := range accounts {
		if a.Archived || a.Type != domain.TypeCreditCard {
			continue
		}
		if _, err := rates.Convert(money.New(1, a.Currency), rates.Base); noRate(err) {
			leftOut = append(leftOut, a.Name)
			continue
		}
		cards = append(cards, a)
	}
	if len(cards) == 0 || len(bounds) < 2 {
		return nil, leftOut, nil
	}
	out := make([]int64, 0, len(bounds)-1)
	for _, cutoff := range bounds[1:] {
		cutoffDay := dateutil.CalendarDayUTC(cutoff)
		upto := make([]domain.Transaction, 0, len(txns))
		for _, txn := range txns {
			if cardDay(txn.Date, cutoff).Before(cutoffDay) {
				upto = append(upto, txn)
			}
		}
		balances, err := ledger.Balances(cards, upto)
		if err != nil {
			return nil, leftOut, err
		}
		total := money.Zero(rates.Base)
		for _, a := range cards {
			owed, err := rates.Convert(money.New(owedMinor(a, balances[a.ID].Amount), a.Currency), rates.Base)
			if err != nil {
				return nil, leftOut, err
			}
			if total, err = total.Add(owed); err != nil {
				return nil, leftOut, err
			}
		}
		out = append(out, total.Amount)
	}
	return out, leftOut, nil
}

// owedMinor is what a debt owes at a stored balance: nothing when it was paid too much.
func owedMinor(a domain.Account, stored int64) int64 {
	return reconcile.OwedMinor(reconcile.Stated(stored, reconcile.ConventionFor(a)))
}

func noRate(err error) bool {
	return errors.Is(err, currency.ErrUnknownRate) || errors.Is(err, currency.ErrInvalidRate)
}

// cardDay returns a transaction's calendar day in cutoff's time zone, or its own calendar day when
// cutoff is a timezone-free UTC midnight date.
func cardDay(txnDate, cutoff time.Time) time.Time {
	if cutoff.Location() != time.UTC {
		return dateutil.RecordedDay(txnDate, cutoff)
	}
	return dateutil.CalendarDayUTC(txnDate)
}
