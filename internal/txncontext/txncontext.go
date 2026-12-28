// SPDX-License-Identifier: MIT

// Package txncontext describes one transaction to a condition: the variables and names that a
// workflow's or a self-resolving task's condition may use when it is looking at a transaction.
//
// Every caller builds them here, so txn_amount or cf_txn_project mean the same in each of them.
package txncontext

import (
	"maps"
	"math"
	"strings"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/customfields"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/payeebase"
	"github.com/monstercameron/CashFlux/internal/workflow"
)

// Prefix starts the name of every variable that needs a transaction to look at.
const Prefix = "txn_"

// CustomPrefix starts the name of a transaction's custom fields.
const CustomPrefix = "cf_txn_"

// Dataset is what a transaction's description is looked up in.
type Dataset struct {
	// Vars are the household's own variables, which the transaction's are added to.
	Vars map[string]float64
	// Amounts holds exact formatted money values for household amount variables.
	Amounts      map[string]string
	Transactions []domain.Transaction
	Accounts     []domain.Account
	Categories   []domain.Category
	CustomFields []customfields.Def
	// Rates are the exchange rates into the household's main currency, in which conditions compare amounts,
	// with the decimals that it counts each currency in.
	Rates currency.Rates
}

// AmountNames are the variables that hold money. They are in the main currency, and a transaction whose
// currency has no exchange rate does not have them: its bare number would be compared with another money.
var AmountNames = []string{"txn_amount", "txn_abs", "txn_payee_typical"}

// New returns the full description of txn.
func New(txn domain.Transaction, d Dataset) workflow.Context {
	defs := TransactionFields(d.CustomFields)
	return workflow.Context{
		Vars:    Vars(d.Vars, txn, d.Transactions, defs, d.Rates),
		Strs:    Strings(txn, d.Accounts, d.Categories, defs),
		Amounts: Amounts(d.Amounts, txn, d.Transactions, d.Rates.TwoDecimals),
		TxnID:   txn.ID,
	}
}

// Amounts returns a copy of base with the transaction's formatted money figures added, using the
// transaction's own currency and the household's decimal units.
func Amounts(base map[string]string, txn domain.Transaction, transactions []domain.Transaction, units currency.Units) map[string]string {
	out := make(map[string]string, len(base)+3)
	maps.Copy(out, base)
	out["txn_amount"] = units.AmountText(txn.Amount)
	absMinor := txn.Amount.Amount
	if absMinor < 0 {
		if pos, err := money.Neg(absMinor); err == nil {
			absMinor = pos
		}
	}
	out["txn_abs"] = units.AmountText(money.New(absMinor, txn.Amount.Currency))
	typicalMinor := int64(0)
	if typical, ok := payeebase.Typical(transactions, txn); ok {
		typicalMinor = typical
	}
	out["txn_payee_typical"] = units.AmountText(money.New(typicalMinor, txn.Amount.Currency))
	return out
}

// TransactionFields returns the custom fields that belong to transactions.
func TransactionFields(defs []customfields.Def) []customfields.Def {
	var out []customfields.Def
	for _, def := range defs {
		if def.EntityType == "transaction" {
			out = append(out, def)
		}
	}
	return out
}

// Vars returns a copy of base with the transaction's numbers added.
//
// txn_amount, txn_abs and txn_payee_typical are in the main currency; see AmountNames.
//
// txn_payee_typical and txn_vs_typical say what the merchant normally charges and how this
// charge compares, 1.2 being twenty percent more than usual. Both are 0 when the merchant has too
// little history, so a condition such as txn_vs_typical > 1.15 is false for a first charge.
//
// A transaction's own custom field replaces the household total of the same name. A field the
// transaction does not carry reads 0.
func Vars(base map[string]float64, txn domain.Transaction, transactions []domain.Transaction, defs []customfields.Def, rates currency.Rates) map[string]float64 {
	vars := make(map[string]float64, len(base)+len(defs)+4)
	maps.Copy(vars, base)
	typical, known := payeebase.Typical(transactions, txn)
	vars["txn_vs_typical"] = 0
	if known {
		vars["txn_vs_typical"] = math.Abs(float64(txn.Amount.Amount)) / float64(typical)
	}
	for _, name := range AmountNames {
		delete(vars, name)
	}
	if amount, ok := InMain(txn.Amount, rates); ok {
		vars["txn_amount"], vars["txn_abs"] = amount, math.Abs(amount)
	}
	if usual, ok := InMain(money.New(typical, txn.Amount.Currency), rates); ok {
		vars["txn_payee_typical"] = usual
	}
	for _, def := range defs {
		switch def.Type {
		case customfields.TypeNumber:
			vars[CustomPrefix+def.Key] = number(txn.Custom[def.Key])
		case customfields.TypeBool:
			vars[CustomPrefix+def.Key] = 0
			if yes, _ := txn.Custom[def.Key].(bool); yes {
				vars[CustomPrefix+def.Key] = 1
			}
		}
	}
	return vars
}

// InMain returns an amount in the main currency as a number that a condition compares, and false when there
// is no exchange rate for it. Without a main currency there is nothing to convert.
func InMain(amount money.Money, rates currency.Rates) (float64, bool) {
	if rates.Base != "" && amount.Currency != rates.Base {
		converted, err := rates.Convert(amount, rates.Base)
		if err != nil {
			return 0, false
		}
		amount = converted
	}
	return float64(amount.Amount) / math.Pow10(rates.TwoDecimals.Decimals(amount.Currency)), true
}

// Strings returns the transaction's names and texts. One that it does not have reads "". Lines of a
// bank's file have a text and no payee, so the text stands for the payee, as in payeebase.Key.
func Strings(txn domain.Transaction, accounts []domain.Account, categories []domain.Category, defs []customfields.Def) map[string]string {
	payee := txn.Payee
	if strings.TrimSpace(payee) == "" {
		payee = txn.Desc
	}
	strs := map[string]string{
		"txn_payee":    payee,
		"txn_desc":     txn.Desc,
		"txn_tags":     strings.Join(txn.Tags, ","),
		"txn_account":  "",
		"txn_category": "",
	}
	for _, account := range accounts {
		if account.ID == txn.AccountID {
			strs["txn_account"] = account.Name
			break
		}
	}
	for _, category := range categories {
		if category.ID == txn.CategoryID {
			strs["txn_category"] = category.Name
			break
		}
	}
	for _, def := range defs {
		if def.Type == customfields.TypeNumber || def.Type == customfields.TypeBool {
			continue
		}
		strs[CustomPrefix+def.Key], _ = txn.Custom[def.Key].(string)
	}
	return strs
}

func number(value any) float64 {
	switch n := value.(type) {
	case float64:
		return n
	case int:
		return float64(n)
	default:
		return 0
	}
}
