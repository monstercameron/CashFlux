// SPDX-License-Identifier: MIT

package settings_test

import (
	"errors"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/kernel/settings"
	"github.com/monstercameron/CashFlux/internal/mainmoney"
	"github.com/monstercameron/CashFlux/internal/money"
)

// The amounts of a budget, a bill, a transfer still to be made and a template were given the main currency, and nothing
// says that it is right. One of a second bill was changed by somebody since, so that nobody has to ask about it.
func TestAssumedAmounts(t *testing.T) {
	f, api, _ := household(t)
	if none, err := api.Assumed(t.Context()); err != nil || !reflect.DeepEqual(none, settings.Assumed{}) {
		t.Fatalf("without any: %+v, %v", none, err)
	}
	usd := func(minor int64) money.Money { return money.New(minor, "USD") }
	given := func(minor int64) *money.Money { m := usd(minor); return &m }
	kerneltest.Seed(t, f, kernel.Accounts, domain.Account{ID: "bank", Name: "Bank", OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared, Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "USD", OpeningBalance: usd(0)})
	kerneltest.Seed(t, f, kernel.Budgets, domain.Budget{ID: "food", Name: "Food", CategoryID: "food", OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared, Period: domain.PeriodMonthly, Limit: usd(500_00), Assumed: given(500_00)})
	kerneltest.Seed(t, f, kernel.Recurring,
		domain.Recurring{ID: "gym", Label: "Gym", Amount: usd(-40_00), Assumed: given(-40_00), Cadence: domain.CadenceMonthly, NextDue: today.AddDate(0, 0, 9)},
		domain.Recurring{ID: "rent", Label: "Rent", Amount: usd(-900_00), Assumed: given(-800_00), Cadence: domain.CadenceMonthly, NextDue: today.AddDate(0, 0, 9)})
	kerneltest.Seed(t, f, kernel.Earmarks, domain.Earmark{ID: "move", DestinationID: "bank", DestinationKind: domain.EarmarkKindAccount, Amount: usd(70_00), Currency: "USD", Assumed: given(70_00)})
	f.Store.Write(t, "appkv", mainmoney.TemplatesKey, `{"items":[{"id":"t","name":"Lunch","amountMinor":1250,"currency":"USD","assumed":{"Amount":1250,"Currency":"USD"}}]}`)

	all, err := api.Assumed(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	want := []settings.AssumedAmount{{Kind: settings.AssumedBudget, Name: "Food", Amount: usd(500_00)}, {Kind: settings.AssumedBill, Name: "Gym", Amount: usd(-40_00)},
		{Kind: settings.AssumedTransfer, Name: "Bank", Amount: usd(70_00)}, {Kind: settings.AssumedTemplate, Name: "Lunch", Amount: usd(12_50)}}
	if all.Currency != "USD" || !slices.Equal(all.Amounts, want) || all.Readings[0].Currency != "USD" || !all.Readings[0].Likely {
		t.Fatalf("%+v", all)
	}
	reads := func(code, then string) []money.Money {
		i := slices.IndexFunc(all.Readings, func(r settings.AssumedReading) bool { return r.Currency == code && r.Then == then })
		if i < 0 {
			t.Fatalf("%s stored as %s is not offered", code, then)
		}
		return all.Readings[i].Amounts
	}
	yen, dinar := reads("JPY", "USD"), reads("KWD", "USD")
	if yen[0] != money.New(500, "JPY") || yen[3] != money.New(13, "JPY") || reads("JPY", "JPY")[0] != money.New(500_00, "JPY") || dinar[1] != money.New(-40_000, "KWD") {
		t.Errorf("yen %v, dinars %v", yen, dinar)
	}

	for name, c := range map[string]struct {
		answer settings.Answer
		code   string
	}{
		"no currency":            {settings.Answer{Currency: "ABC"}, settings.ProblemAnswerCurrency},
		"no currency of then":    {settings.Answer{Currency: "JPY", Then: "?"}, settings.ProblemAnswerCurrency},
		"it can mean two things": {settings.Answer{Currency: "JPY"}, settings.ProblemAnswerThen},
	} {
		var refused *kernel.InvalidError
		if _, err := api.NameAssumed(t.Context(), c.answer, all.Stamp); !errors.As(err, &refused) || refused.Problems[0].Code != c.code {
			t.Errorf("%s: %v", name, err)
		}
	}
	if _, err := api.NameAssumed(t.Context(), settings.Answer{Currency: "EUR"}, "old"); !errors.Is(err, kernel.ErrConflict) {
		t.Errorf("other amounts than those that were shown: %v", err)
	}

	before := f.Store.Dump()
	receipt, err := api.NameAssumed(t.Context(), settings.Answer{Currency: "jpy", Then: "usd"}, all.Stamp)
	if err != nil {
		t.Fatal(err)
	}
	bills := kerneltest.All(t, f, kernel.Recurring)
	if b := kerneltest.All(t, f, kernel.Budgets)[0]; b.Limit != yen[0] || b.Assumed != nil || bills[0].Amount != yen[1] || bills[1].Amount != usd(-900_00) || kerneltest.All(t, f, kernel.Earmarks)[0].Amount != yen[2] {
		t.Errorf("budget %+v, bills %+v", b, bills)
	}
	if got := valueOf(t, f, "appkv", mainmoney.TemplatesKey); !strings.Contains(got, `"amountMinor":13,"currency":"JPY"`) || strings.Contains(got, "assumed") {
		t.Errorf("templates: %s", got)
	}
	if again, err := api.NameAssumed(t.Context(), settings.Answer{Currency: "EUR"}, all.Stamp); err != nil || again.Changed() {
		t.Errorf("answered already: %v", err)
	}
	if _, err := f.Undo(t.Context(), receipt); err != nil {
		t.Fatal(err)
	}
	after := f.Store.Dump()
	delete(before, kernel.History.Table())
	delete(after, kernel.History.Table())
	if !reflect.DeepEqual(after, before) {
		t.Error("the Undo is not exact")
	}
	// To say that the assumption was right changes no amount, and ends the question.
	if _, err := api.NameAssumed(t.Context(), settings.Answer{Currency: "USD", Then: "USD"}, all.Stamp); err != nil {
		t.Fatal(err)
	}
	if left, err := api.Assumed(t.Context()); err != nil || len(left.Amounts) != 0 || kerneltest.All(t, f, kernel.Budgets)[0].Limit != usd(500_00) {
		t.Errorf("%+v, %v", left, err)
	}
}

// A record that cannot be read is not passed over.
func TestAssumedAmountsThatCannotBeRead(t *testing.T) {
	for _, table := range []string{"budgets", "recurring", "accounts", "earmarks"} {
		f, api, _ := household(t)
		f.Store.Write(t, table, "broken", "{")
		if _, err := api.Assumed(t.Context()); err == nil {
			t.Errorf("%s: it was hidden", table)
		}
		f.Store.Write(t, table, "broken", nil)
	}
}
