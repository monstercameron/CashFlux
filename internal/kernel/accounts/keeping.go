// SPDX-License-Identifier: MIT

package accounts

import (
	"slices"

	"github.com/monstercameron/CashFlux/internal/accountedit"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernelread"
	"github.com/monstercameron/CashFlux/internal/txntemplate"
)

// What an Undo would change about an account whose records do not let it, each with the account's name.
// The form refuses the same with ProblemCurrencyFixed, ProblemKindFixed and ProblemTaxKindFixed.
const (
	RuleCurrency = "accounts.rule.currency"
	RuleKind     = "accounts.rule.kind"
	RuleTaxKind  = "accounts.rule.taxKind"
	RuleHandle   = "accounts.rule.handle" // two accounts that have one name in formulas
)

// handles finds two accounts that formulas cannot tell apart.
var handles = kernel.Twins(kernel.Accounts, sameHandle, func(a, b domain.Account) kernel.Problem {
	return kernel.Problem{Field: string(accountedit.FieldVarName), Code: RuleHandle, Args: []any{a.Name, b.Name}}
})

// turns reports what changes about an account that its records rely on: the currency of amounts, the sign
// of transactions, and how sales are taxed. The correction of an old debt, and its Undo, turn the entries along
// with the account. keepSign and keepConverted look at those that stay.
func turns(prior, next domain.Account) (currency, sign, tax bool) {
	corrected := prior.Class == next.Class && (prior.DebtRepair == nil) != (next.DebtRepair == nil)
	return prior.Currency != next.Currency, !corrected && accountedit.SignChanged(prior, next),
		(prior.Type == domain.TypeRetirement) != (next.Type == domain.TypeRetirement)
}

// currencyCode reports whether code is a usable 3-letter uppercase currency code (matching validate).
// Damaged records with blank or non-code currencies may still be repaired in place.
func currencyCode(code string) bool {
	if len(code) != 3 {
		return false
	}
	for _, r := range code {
		if r < 'A' || r > 'Z' {
			return false
		}
	}
	return true
}

// fixed returns which of that the records of the account do not let change.
func fixed(prior, next domain.Account, recorded accountedit.Holders) (out []kernel.Problem) {
	currency, sign, tax := turns(prior, next)
	if currency && currencyCode(prior.Currency) && recorded.Hold(next.ID) {
		out = append(out, kernel.Problem{Field: string(accountedit.FieldCurrency), Code: ProblemCurrencyFixed})
	}
	if sign && recorded.Booked(next.ID) {
		out = append(out, kernel.Problem{Field: string(accountedit.FieldType), Code: ProblemKindFixed})
	}
	if tax && recorded.HasSales(next.ID) {
		out = append(out, kernel.Problem{Field: string(accountedit.FieldType), Code: ProblemTaxKindFixed})
	}
	return out
}

// keepMeaning refuses an Undo after which records of an account would mean something else than when they
// were written: those that came since when the account goes back to what it was, and those that come back
// when the account is something else by now.
func keepMeaning(tx *kernel.Tx) error {
	if !tx.Undoing() {
		return nil
	}
	accounts, err := kernel.List(tx, kernel.Accounts)
	if err != nil {
		return err
	}
	since, err := tx.Since()
	if err != nil {
		return err
	}
	var recorded *accountedit.Holders // read when an account turns, which is rare
	check := func(prior, next domain.Account, counts func(kernel.RecordRef) bool) error {
		if currency, sign, tax := turns(prior, next); !currency && !sign && !tax {
			return nil
		}
		if recorded == nil {
			all, err := holders(tx, tx.Today())
			if err != nil {
				return err
			}
			recorded = &all
		}
		for _, problem := range fixed(prior, next, only(*recorded, counts)) {
			codes := map[string]string{ProblemCurrencyFixed: RuleCurrency, ProblemKindFixed: RuleKind, ProblemTaxKindFixed: RuleTaxKind}
			return kernel.Breaks(kernel.Problem{Field: problem.Field, Code: codes[problem.Code], Args: []any{next.Name}})
		}
		return nil
	}
	for _, next := range accounts {
		ref := kernel.RefOf(kernel.Accounts, next.ID)
		now, there, err := kernel.Get(tx.Before(), kernel.Accounts, next.ID)
		if err == nil && there && tx.Writes(ref) {
			err = check(now, next, func(record kernel.RecordRef) bool {
				return !tx.Writes(record) && (since.Changed(ref) || since.Changed(record))
			})
		}
		if err != nil {
			return err
		}
		if !since.Changed(ref) {
			continue
		}
		then, there, err := kernel.Earlier(tx, kernel.Accounts, next.ID)
		if err == nil && there {
			err = check(then, next, tx.Restores)
		}
		if err != nil {
			return err
		}
	}
	return nil
}

// only leaves out the holders that keep does not return true for.
func only(h accountedit.Holders, keep func(kernel.RecordRef) bool) accountedit.Holders {
	return accountedit.Holders{
		Transactions: those(kernel.Transactions, h.Transactions, keep),
		Holdings:     those(kernel.Holdings, h.Holdings, keep),
		Sales:        those(kernel.RealizedSales, h.Sales, keep),
		Recurring:    those(kernel.Recurring, h.Recurring, keep),
		Goals:        those(kernel.Goals, h.Goals, keep),
		Earmarks:     those(kernel.Earmarks, h.Earmarks, keep),
		DebtPayments: those(kernel.DebtPayments, h.DebtPayments, keep),
		Sweeps:       those(kernel.SweepRules, h.Sweeps, keep),
		Workflows:    those(kernel.Workflows, h.Workflows, keep),
		Rules:        those(kernel.Rules, h.Rules, keep),
		Templates:    inValue(kernel.Values, txntemplate.Key, h.Templates, keep),
		RoundUps:     inValue(kernel.SettingValues, kernelread.PreferencesKey, h.RoundUps, keep),
	}
}

// inValue is those for what is kept together in one named value.
func inValue[T any](space kernel.Keyspace, name string, all []T, keep func(kernel.RecordRef) bool) []T {
	if !keep(kernel.RecordRef{Table: space.Table(), ID: name}) {
		return nil
	}
	return all
}

func those[T any](from kernel.Collection[T], all []T, keep func(kernel.RecordRef) bool) []T {
	return slices.DeleteFunc(slices.Clone(all), func(v T) bool { return !keep(kernel.RefOf(from, from.ID(v))) })
}
