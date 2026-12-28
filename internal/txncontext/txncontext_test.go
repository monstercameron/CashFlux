// SPDX-License-Identifier: MIT

package txncontext

import (
	"testing"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/customfields"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/workflow"
)

func TestNewDescribesTheTransaction(t *testing.T) {
	charge := func(id string, minor int64) domain.Transaction {
		return domain.Transaction{ID: id, Payee: "Gym", Amount: money.New(minor, "USD")}
	}
	txn := charge("now", -6000)
	txn.AccountID, txn.CategoryID, txn.Desc, txn.Tags = "a", "c", "June", []string{"x", "y"}
	txn.Custom = map[string]any{"miles": 12.5, "count": 3, "work": true, "project": "Roof"}
	d := Dataset{
		Vars:         map[string]float64{"net_worth": 10, "cf_txn_miles": 900},
		Transactions: []domain.Transaction{charge("1", -5000), charge("2", -5000), charge("3", -5000), charge("4", -5000), txn},
		Accounts:     []domain.Account{{ID: "b", Name: "Savings"}, {ID: "a", Name: "Checking"}},
		Categories:   []domain.Category{{ID: "c", Name: "Health"}},
		CustomFields: []customfields.Def{
			{Key: "miles", EntityType: "transaction", Type: customfields.TypeNumber},
			{Key: "count", EntityType: "transaction", Type: customfields.TypeNumber},
			{Key: "empty", EntityType: "transaction", Type: customfields.TypeNumber},
			{Key: "work", EntityType: "transaction", Type: customfields.TypeBool},
			{Key: "home", EntityType: "transaction", Type: customfields.TypeBool},
			{Key: "project", EntityType: "transaction", Type: customfields.TypeText},
			{Key: "colour", EntityType: "account", Type: customfields.TypeText},
		},
	}
	got := New(txn, d)
	for name, want := range map[string]float64{
		"net_worth": 10, "txn_amount": -60, "txn_abs": 60, "txn_payee_typical": 50, "txn_vs_typical": 1.2,
		"cf_txn_miles": 12.5, "cf_txn_count": 3, "cf_txn_empty": 0, "cf_txn_work": 1, "cf_txn_home": 0,
	} {
		if value, ok := got.Vars[name]; !ok || value != want {
			t.Errorf("%s = %v (known %v), want %v", name, value, ok, want)
		}
	}
	for name, want := range map[string]string{
		"txn_payee": "Gym", "txn_desc": "June", "txn_tags": "x,y", "txn_account": "Checking", "txn_category": "Health", "cf_txn_project": "Roof",
	} {
		if value, ok := got.Strs[name]; !ok || value != want {
			t.Errorf("%s = %q (known %v), want %q", name, value, ok, want)
		}
	}
	if _, ok := got.Strs["cf_txn_colour"]; ok {
		t.Error("an account's custom field was offered for a transaction")
	}
	if got.TxnID != "now" || d.Vars["cf_txn_miles"] != 900 {
		t.Error("the id is missing or the household's variables were changed in place")
	}
}

// A merchant with no history and a transaction with no account can still be tested by a condition.
func TestNewWithoutAnythingToLookUp(t *testing.T) {
	ctx := New(domain.Transaction{ID: "1", Amount: money.New(-500, "JPY")}, Dataset{})
	for _, condition := range []string{"txn_vs_typical == 0", "txn_amount == -500", `txn_account == ""`, `txn_category == ""`} {
		if ok, err := workflow.Eval(condition, ctx); err != nil || !ok {
			t.Errorf("%s = %v, %v", condition, ok, err)
		}
	}
}

// A line of a bank's file has a text and no payee.
func TestTheTextStandsForAMissingPayee(t *testing.T) {
	for _, payee := range []string{"", " "} {
		if got := Strings(domain.Transaction{Payee: payee, Desc: "UBER TRIP"}, nil, nil, nil)["txn_payee"]; got != "UBER TRIP" {
			t.Errorf("payee %q: got %q", payee, got)
		}
	}
}

// A condition compares amounts in the main currency. Without an exchange rate there is no amount at all,
// also when the household has a figure of that name.
func TestAmountsAreInTheMainCurrency(t *testing.T) {
	d := Dataset{Vars: map[string]float64{"txn_abs": 7}, Rates: currency.Rates{Base: "USD", Rates: currency.Quotes(map[string]float64{"EUR": 1.25})}}
	for _, c := range []struct {
		amount money.Money
		want   float64
		known  bool
	}{{money.New(-10000, "USD"), 100, true}, {money.New(-10000, "EUR"), 125, true}, {money.New(-9000, "JPY"), 0, false}} {
		got := New(domain.Transaction{ID: "1", Payee: "Shop", Amount: c.amount}, d)
		if abs, ok := got.Vars["txn_abs"]; ok != c.known || abs != c.want {
			t.Errorf("%v: txn_abs = %v (known %v)", c.amount, abs, ok)
		}
		for _, name := range AmountNames {
			if _, ok := got.Vars[name]; ok != c.known {
				t.Errorf("%v: %s is known: %v", c.amount, name, ok)
			}
		}
		if want := d.Rates.TwoDecimals.AmountText(c.amount.Abs()); got.Amounts["txn_abs"] != want {
			t.Errorf("a message would say %q instead of %q", got.Amounts["txn_abs"], want)
		}
	}
}
