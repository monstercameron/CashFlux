// SPDX-License-Identifier: MIT

// Package mainmoney knows the amounts a household keeps in its main currency without the currency
// beside them. Another main currency would silently give each of them another value, so whoever changes
// it has to convert them, and whoever offers a choice of currency has to ask whether there are any.
//
// An amount that is saved with its currency (money.Money) does not belong here, nor do the numbers in
// rules, workflows and formulas: nobody can tell what those mean. Better still is not to add to this
// list: save new amounts as money.Money.
package mainmoney

import (
	"slices"

	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/notify"
	"github.com/monstercameron/CashFlux/internal/prefs"
)

// Kind says what an amount is for.
type Kind string

// The amounts in the household's settings, its preferences and its limits for alerts.
const (
	Income      Kind = "income"      // the monthly income a person typed
	Paycheck    Kind = "paycheck"    // the least that counts as pay
	Flexible    Kind = "flexible"    // the flexible budget
	Large       Kind = "large"       // alert for large transactions
	Low         Kind = "low"         // alert for low balances
	Pay         Kind = "pay"         // alert for pay
	Unusual     Kind = "unusual"     // alert for unusual charges
	SweepKeep   Kind = "sweepKeep"   // kept in the account before spare money moves
	RoundUpStep Kind = "roundUpStep" // the step of round-ups
)

// The amounts in the values of Places.
const (
	RetirementAdd   Kind = "retirementAdd"   // added each year until work ends
	RetirementSpend Kind = "retirementSpend" // spent each year after that
	Keep            Kind = "keep"            // cash to have at all times, as earlier versions kept it
	Divide          Kind = "divide"          // the amount to divide on Allocate
	DivideKeep      Kind = "divideKeep"      // held back when it is divided
	DivideMost      Kind = "divideMost"      // the most for one place
	DebtExtra       Kind = "debtExtra"       // paid towards debts on top, each month
	TaxLast         Kind = "taxLast"         // the tax of last year
	TaxIncome       Kind = "taxIncome"       // the income of last year
	TaxPaid         Kind = "taxPaid"         // paid ahead this year
	ViewLimit       Kind = "viewLimit"       // the total from which a saved view tells about itself
	ViewFrom        Kind = "viewFrom"        // the smallest transaction a saved view shows
	ViewTo          Kind = "viewTo"          // the largest
)

// Amount is one that is set.
type Amount struct {
	Kind Kind
	// Name is that of the saved view, the plan or the goal, and empty for everything a household has only
	// once. Part is what a line of a plan is called.
	Name, Part string
	// Money is above zero, and below it for what goes out in a plan.
	Money money.Money
}

// InSettings returns the amounts that are set in the settings, the preferences and the limits.
func InSettings(flexible int64, p prefs.Prefs, limits notify.RuleConfig, base string) []Amount {
	all := []Amount{
		{Kind: Income, Money: money.New(p.MonthlyIncomeMinor, base)},
		{Kind: Paycheck, Money: money.New(p.BudgetPaycheckMinMinor, base)},
		{Kind: Flexible, Money: money.New(flexible, base)},
		{Kind: Large, Money: money.New(limits.Thresholds[notify.RuleLarge], base)},
		{Kind: Low, Money: money.New(limits.Thresholds[notify.RuleLowBalance], base)},
		{Kind: Pay, Money: money.New(limits.Thresholds[notify.RulePaycheck], base)},
		{Kind: Unusual, Money: money.New(limits.Thresholds[notify.RuleUnusual], base)},
		{Kind: SweepKeep, Money: money.New(p.SweepBufferMinor, base)},
		{Kind: RoundUpStep, Money: money.New(p.RoundUpGranularityMinor, base)},
	}
	return slices.DeleteFunc(all, func(a Amount) bool { return !a.Money.IsPositive() })
}
