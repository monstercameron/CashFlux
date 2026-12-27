// SPDX-License-Identifier: MIT

// Package neededrates says which exchange rates a household is asked for.
package neededrates

import (
	"slices"
	"time"

	"github.com/monstercameron/CashFlux/internal/balancesheet"
	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/goalplan"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernelread"
	"github.com/monstercameron/CashFlux/internal/kernelread/saving"
	"github.com/monstercameron/CashFlux/internal/lookback"
)

// Months is how many months of income and spending Home shows, with the running one.
const Months = 4

// Figures are what Home adds up: everybody's, or those of one member.
type Figures struct {
	Accounts []domain.Account
	Goals    []goalplan.Goal
	// Budgets, Spend and Flow are the currencies without a rate in the budgets of today, in what can still be
	// spent, and in the income and spending of the last Months.
	Budgets, Spend, Flow []string
}

// Missing returns the currencies, sorted, without an exchange rate that some figure needs. Nobody is asked for
// the rate of a currency in which there is nothing.
func (f Figures) Missing(transactions []domain.Transaction, rates currency.Rates, today time.Time) ([]string, error) {
	worth, err := balancesheet.MissingThrough(f.Accounts, transactions, today, rates)
	if err != nil {
		return nil, err
	}
	all := slices.Concat(worth.Net, f.Budgets, f.Spend, f.Flow)
	for _, goal := range f.Goals {
		if !goal.Archived {
			all = append(all, goal.Missing...)
		}
	}
	all = slices.DeleteFunc(all, func(code string) bool { return code == "" || rates.Has(code) })
	slices.Sort(all)
	return slices.Compact(all), nil
}

// Of returns what Home asks for when it is about the whole household. Home itself, the alerts, the page of
// exchange rates and the assistant all say this.
func Of(r kernel.Reader, now time.Time) ([]string, error) {
	household, err := kernel.Settings(r)
	if err != nil {
		return nil, err
	}
	rates := kernelread.Rates(household)
	if rated, err := allRated(r, rates); err != nil || rated {
		return nil, err
	}
	in, err := kernelread.Budgets(r, now)
	if err != nil {
		return nil, err
	}
	budgets, err := kernel.List(r, kernel.Budgets)
	if err != nil {
		return nil, err
	}
	links, err := kernel.List(r, kernel.TxnLinks)
	if err != nil {
		return nil, err
	}
	book, err := saving.ReadShared(r, now, in.Accounts, in.Transactions, in.Recurring)
	if err != nil {
		return nil, err
	}
	spend, err := book.ToSpend(saving.View{})
	if err != nil {
		return nil, err
	}
	past, err := lookback.New(in.Transactions, links, rates, book.Today, lookback.Asked{})
	if err != nil {
		return nil, err
	}
	month := dateutil.MonthStart(book.Today)
	flow, err := past.Flow(lookback.Period{From: dateutil.AddMonths(month, 1-Months), To: book.Today})
	if err != nil {
		return nil, err
	}
	return Figures{Accounts: in.Accounts, Goals: book.Goals, Budgets: in.Lacking(budgets, dateutil.AddMonths(month, 1)),
		Spend: spend.Left.Missing, Flow: flow.Kept.NoRate}.Missing(in.Transactions, rates, book.Today)
}

// allRated reports whether there is a rate for every currency that a record names, so that there is nothing to
// look for.
func allRated(r kernel.Reader, rates currency.Rates) (bool, error) {
	accounts, err := kernel.List(r, kernel.Accounts)
	if err != nil {
		return false, err
	}
	budgets, err := kernel.List(r, kernel.Budgets)
	if err != nil {
		return false, err
	}
	goals, err := kernel.List(r, kernel.Goals)
	if err != nil {
		return false, err
	}
	items, err := kernelread.Recurring(r)
	if err != nil {
		return false, err
	}
	decided, err := kernel.List(r, kernel.Earmarks)
	if err != nil {
		return false, err
	}
	// An entry has the currency of its account.
	var codes []string
	for _, account := range accounts {
		codes = append(codes, account.Currency)
	}
	for _, budget := range budgets {
		codes = append(codes, budget.Limit.Currency)
	}
	for _, goal := range goals {
		codes = append(codes, goal.TargetAmount.Currency, goal.CurrentAmount.Currency)
		for _, part := range goal.Allocations {
			codes = append(codes, part.Amount.Currency)
		}
	}
	for _, item := range items {
		codes = append(codes, item.Amount.Currency)
	}
	for _, one := range decided {
		codes = append(codes, one.Amount.Currency)
	}
	return !slices.ContainsFunc(codes, func(code string) bool { return code != "" && !rates.Has(code) }), nil
}
