// SPDX-License-Identifier: MIT

package accounts_test

import (
	"errors"
	"slices"
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/accounts"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/kernelread"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/rules"
	"github.com/monstercameron/CashFlux/internal/txntemplate"
	"github.com/monstercameron/CashFlux/internal/workflow"
)

// holding is a record, or a named value, that reads an amount in the currency of the account "spare".
type holding struct {
	name string
	put  func(t *testing.T, f *kerneltest.Fixture, there bool) kernel.Receipt
}

func holds[T any](name string, c kernel.Collection[T], value T) holding {
	return holding{name, func(t *testing.T, f *kerneltest.Fixture, there bool) kernel.Receipt {
		return writes(t, f, c, value, there)
	}}
}

func holdsValue(name string, space kernel.Keyspace, key, value string) holding {
	return holding{name, func(t *testing.T, f *kerneltest.Fixture, there bool) kernel.Receipt {
		t.Helper()
		f.Clock.Set(f.Now().Add(1))
		receipt, err := f.Do(t.Context(), kernel.Command{Name: "test.value", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
			if there {
				return kernel.SetValue(tx, space, key, value)
			}
			return kernel.ClearValue(tx, space, key)
		}})
		if err != nil {
			t.Fatal(err)
		}
		return receipt
	}}
}

// holdings has an example of everything that keeps an account in its currency, by what kernel.Naming calls it.
func holdings() map[string][]holding {
	five := money.New(5_00, "USD")
	moves := workflow.Action{Kind: workflow.ActionTransfer, TransferFromAccountID: "spare", TransferToAccountID: "savings", TransferAmount: 50_00}
	return map[string][]holding{
		kernel.Transactions.Table(): {{"a payment", func(t *testing.T, f *kerneltest.Fixture, there bool) kernel.Receipt {
			code := record(t, f, kernel.Accounts, "spare").Currency
			return writes(t, f, kernel.Transactions, domain.Transaction{ID: "x", AccountID: "spare", Date: day(10), Payee: "Shop", Amount: money.New(-5_00, code)}, there)
		}}},
		kernel.Holdings.Table(): {holds("a holding", kernel.Holdings, domain.Holding{ID: "x", AccountID: "spare", Ticker: "VTI"})},
		kernel.RealizedSales.Table(): {
			holds("a sale", kernel.RealizedSales, domain.RealizedSale{ID: "x", AccountID: "spare"}),
		},
		kernel.Recurring.Table(): {holds("a bill", kernel.Recurring, domain.Recurring{ID: "x", Label: "Gym", AccountID: "spare", Amount: money.New(-5_00, "USD")})},
		kernel.Goals.Table(): {holds("money set aside", kernel.Goals, domain.Goal{ID: "x", Name: "Trip", TargetAmount: five, CurrentAmount: five,
			Allocations: []domain.GoalAllocation{{AccountID: "spare", Amount: five}}})},
		kernel.Earmarks.Table():     {holds("a decision", kernel.Earmarks, domain.Earmark{ID: "x", FromID: "spare", DestinationID: "savings", Amount: five})},
		kernel.SweepRules.Table():   {holds("a rule for spare money", kernel.SweepRules, domain.SweepRule{ID: "x", SourceAccountID: "spare", DestAccountID: "savings"})},
		kernel.DebtPayments.Table(): {holds("a divided payment", kernel.DebtPayments, domain.DebtPaymentLink{ID: "x", DebtAccountID: "spare", Currency: "USD"})},
		kernel.Workflows.Table(): {
			holds("a workflow", kernel.Workflows, workflow.Workflow{ID: "x", Name: "Weekly", Enabled: true, Actions: []workflow.Action{moves}}),
			holds("a workflow that is off", kernel.Workflows, workflow.Workflow{ID: "x", Name: "Weekly", Actions: []workflow.Action{{Kind: workflow.ActionNotify}, moves}}),
		},
		kernel.Rules.Table(): {holds("a rule for its amounts", kernel.Rules, rules.Rule{ID: "x", SetReviewed: true, Conditions: []rules.RuleCondition{
			{Field: rules.ConditionFieldAccount, Op: rules.ConditionOpIs, Value: "spare"},
			{Field: rules.ConditionFieldAmount, Op: rules.ConditionOpGte, Value: "5000", Currency: "USD"}}})},
		kernel.Values.Table() + "/" + txntemplate.Key: {holdsValue("a favorite", kernel.Values, txntemplate.Key,
			`{"items":[{"id":"x","name":"Coffee","accountId":"spare","amountMinor":320,"currency":"USD"}]}`)},
		kernel.SettingValues.Table() + "/" + kernelread.PreferencesKey: {holdsValue("the monthly round-up", kernel.SettingValues, kernelread.PreferencesKey,
			`{"roundUpFromAccountId":"spare","roundUpToAccountId":"savings","roundUpGranularityMinor":500}`)},
	}
}

// loose says why the others that name an account do not keep its currency.
var loose = map[string]string{
	"accountgroups":                             "no amount",
	"balance_snapshots":                         "goes along with the account",
	"debt_payee_rules":                          "no amount",
	"documents":                                 "says what a file said",
	"tasks":                                     "no amount",
	"appkv/cashflux:allocate:out:account:":      "a mark",
	"appkv/cashflux:goals:roundupconfig":        "rounds up to whole units of each currency",
	"appkv/cashflux:import-account:":            "no amount",
	"appkv/cashflux:import-draft:":              "a file has its own amounts, and the account says their currency",
	"appkv/cashflux:invest:pools":               "no amount",
	"appkv/cashflux:reconcile:draft:":           "a new currency begins another form (nextForm)",
	"appkv/cashflux:reports":                    "a filter without amounts",
	"appkv/cashflux:saved-reports":              "a filter without amounts",
	"appkv/cashflux:tx-filter":                  "its amounts are in the main currency",
	"settingskv/cashflux:saved-scopes":          "a filter without amounts",
	"settingskv/cashflux:saved-txn-views":       "its amounts are in the main currency",
	"settingskv/cashflux:standing-instructions": "its amount is in the main currency",
}

// Whoever stores something new that names an account says here whether it reads an amount in the currency of the
// account. Then it belongs in accountedit.Holders.
func TestEverythingThatNamesAnAccountSaysWhetherItKeepsTheCurrency(t *testing.T) {
	names, held := kernel.Naming(kernel.Accounts.Table()), holdings()
	for _, name := range names {
		if (len(held[name]) > 0) == (loose[name] != "") {
			t.Errorf("%s names an account: want an example in holdings, or the reason why it does not keep the currency in loose", name)
		}
	}
	for name := range loose {
		if !slices.Contains(names, name) {
			t.Errorf("%s names no account any more", name)
		}
	}
	for name, all := range held {
		if !slices.Contains(names, name) {
			t.Errorf("%s names no account any more", name)
		}
		for _, one := range all {
			t.Run(one.name, func(t *testing.T) { keepsTheCurrency(t, one) })
		}
	}
}

func refusedFor(err error, code string) bool {
	var invalid *kernel.InvalidError
	return errors.As(err, &invalid) && slices.ContainsFunc(invalid.Problems, func(p kernel.Problem) bool { return p.Code == code })
}

func keepsTheCurrency(t *testing.T, one holding) {
	inYen := func(f *kerneltest.Fixture, api accounts.API) (kernel.Receipt, bool, error) {
		f.Clock.Set(f.Now().Add(1))
		form, err := api.Form(t.Context(), "spare")
		if err != nil {
			t.Fatal(err)
		}
		edit := form.Edit
		edit.Details.Currency, edit.Details.Opening, edit.Start = "JPY", money.New(0, "JPY"), nil
		receipt, err := api.Edit(t.Context(), edit)
		return receipt, form.CurrencyFixed, err
	}

	f, api := household(t, ruled)
	one.put(t, f, true)
	if _, fixed, err := inYen(f, api); !fixed || !refusedFor(err, accounts.ProblemCurrencyFixed) {
		t.Errorf("the currency can change: fixed %v, %v", fixed, err)
	}
	one.put(t, f, false)
	changed, fixed, err := inYen(f, api)
	if fixed || err != nil {
		t.Fatalf("without it the currency is fixed %v, %v", fixed, err)
	}
	one.put(t, f, true)
	if err := back(t, f, changed.EntryID); !refusedFor(err, accounts.RuleCurrency) {
		t.Errorf("the change can be undone after it came: %v", err)
	}

	f, api = household(t, ruled)
	one.put(t, f, true)
	gone := one.put(t, f, false)
	if _, _, err := inYen(f, api); err != nil {
		t.Fatal(err)
	}
	if err := back(t, f, gone.EntryID); !refusedFor(err, accounts.RuleCurrency) {
		t.Errorf("it can come back to an account in another currency: %v", err)
	}
}
