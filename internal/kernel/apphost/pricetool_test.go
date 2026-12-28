// SPDX-License-Identifier: MIT

package apphost

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/assistant"
	"github.com/monstercameron/CashFlux/internal/kernel/planning"
	"github.com/monstercameron/CashFlux/internal/money"
)

// The tool of the old chat gives the answer of the Planning page, with the same figures.
func TestThePriceToolSaysWhatPlanningSays(t *testing.T) {
	_, h := assistedHost(t, true, &aiService{state: assistant.NoService})
	for input, try := range map[string]planning.PurchaseTry{
		`{"amount":"100.00"}`:            {Price: "100.00"},
		`{"amount":100.00,"months":0}`:   {Price: "100"},
		`{"amount":"900000.00"}`:         {Price: "900000"},
		`{"amount":"100.00","months":2}`: {Price: "100", Month: h.Kernel.Today().AddDate(0, 0, 1-h.Kernel.Today().Day()).AddDate(0, 2, 0)},
	} {
		page, err := h.Planning.Purchase(t.Context(), try)
		if err != nil || page.Month.IsZero() != try.Month.IsZero() {
			t.Fatalf("%s: %+v, %v", input, page, err)
		}
		want, err := purchaseWords(page, currency.Units{})
		if err != nil {
			t.Fatal(err)
		}
		got, err := PriceTool(t.Context(), h, json.RawMessage(input))
		if err != nil || got != want || len(page.Lines) == 0 || !strings.Contains(got, "\n- price: "+amountWords(money.New(-page.Price.Amount, "USD"), currency.Units{})) {
			t.Errorf("%s: %q, %v, not %q", input, got, err, want)
		}
	}
}

func TestThePriceToolRefuses(t *testing.T) {
	app, h := assistedHost(t, true, &aiService{state: assistant.NoService})
	for _, input := range []string{`{}`, `{"amount":null}`, `{"amount":"1.001"}`, `{"amount":1e100}`, `{"amount":"many"}`, `{"amount":-1}`, `{"amount":0}`,
		`{"amount":"92233720368547758.08"}`, `{"amount":100,"months":-1}`, `{"amount":100,"months":25}`, `{"amount":100,"months":1.5}`, `{not json`} {
		if got, err := PriceTool(t.Context(), h, json.RawMessage(input)); got != "" || !errors.Is(err, kernel.ErrInvalid) {
			t.Errorf("%s: %q, %v", input, got, err)
		}
	}
	if err := app.Store().Close(); err != nil {
		t.Fatal(err)
	}
	if got, err := PriceTool(t.Context(), h, json.RawMessage(`{"amount":"5"}`)); got != "" || err == nil {
		t.Errorf("without records: %q, %v", got, err)
	}
}

// Only money that can be spent pays a price: not what is locked, invested or owed.
func TestThePriceToolCountsOnlyCash(t *testing.T) {
	app, h := emptyHost(t)
	today := h.Kernel.Today()
	put := func(id string, change func(*domain.Account)) {
		t.Helper()
		a := domain.Account{ID: id, Name: id, Type: domain.TypeSavings, Class: domain.ClassAsset, Currency: "JPY", OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared,
			OpeningBalance: money.New(9007199254740995, "JPY"), BalanceAsOf: today}
		change(&a)
		if err := app.PutAccount(a); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := h.Kernel.Do(t.Context(), kernel.Command{Name: "test.currency", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
		now, err := kernel.Settings(tx)
		if err != nil {
			return err
		}
		now.BaseCurrency, now.FXRates = "JPY", nil
		return kernel.PutSettings(tx, now)
	}}); err != nil {
		t.Fatal(err)
	}
	put("locked", func(a *domain.Account) { a.LockUntil = today.AddDate(0, 1, 0) })
	put("stocks", func(a *domain.Account) { a.Type = domain.TypeInvestment })
	put("card", func(a *domain.Account) {
		a.Type, a.Class, a.OpeningBalance = domain.TypeCreditCard, domain.ClassLiability, money.New(-5, "JPY")
	})
	ask := func() string {
		t.Helper()
		got, err := PriceTool(t.Context(), h, json.RawMessage(`{"amount":99999999999999}`))
		if err != nil {
			t.Fatal(err)
		}
		return got
	}
	if got := ask(); !strings.Contains(got, "no account with cash") {
		t.Error(got)
	}
	// An amount at the upper bound is kept exact, and anything past MaxMinor is refused.
	put("savings", func(*domain.Account) {})
	if got := ask(); !strings.Contains(got, "99,999,999,999,999") || !strings.Contains(got, "it ") {
		t.Error(got)
	}
	if _, err := PriceTool(t.Context(), h, json.RawMessage(`{"amount":9007199254740993}`)); err == nil {
		t.Error("expected amount above MaxMinor to be refused")
	}
}

func TestTheWordsAboutAPrice(t *testing.T) {
	price, month := money.New(10000, "USD"), time.Date(2026, 5, 1, 0, 0, 0, 0, time.UTC)
	for state, want := range map[planning.PurchaseState]string{
		planning.PurchaseFits:      "about paying $100.00 in May 2026, for the whole household: it fits, and $3.00 is left",
		planning.PurchaseLater:     "$4.00 is missing. At the usual pace it fits from June 2026.",
		planning.PurchaseNever:     "$4.00 is missing, and the usual pace does not get there.",
		planning.PurchaseNotNow:    "$4.00 is missing. From when it does is not known before 2026-05-04,",
		planning.PurchaseNoPace:    "that is not known before 2026-05-04,",
		planning.PurchaseNoAccount: "there is no account with cash",
	} {
		got, err := purchaseWords(planning.Purchase{State: state, Price: &price, Month: month, Left: money.New(300, "USD"), Short: money.New(400, "USD"),
			By: month.AddDate(0, 1, 0), Ready: month.AddDate(0, 0, 3), Missing: []string{"EUR", "GBP"}, Lines: []planning.Line{{Kind: planning.LineDebts, Months: 2, Amount: price.Neg()}, {Kind: planning.LineDebts, Months: 2, Amount: price}}}, currency.Units{})
		if err != nil || !strings.Contains(got, want) || !strings.HasSuffix(got, "\n- for debts, months: 2: ($100.00)\n- interest that counts as spending already, months: 2: $100.00\nIncomplete: amounts in EUR, GBP are left out, because there is no exchange rate.") {
			t.Errorf("%s: %q, %v", state, got, err)
		}
	}
	early, err := purchaseWords(planning.Purchase{State: planning.PurchaseNever, Price: &price, Month: month, Short: money.New(400, "USD"), Sooner: &planning.Sooner{Left: money.New(300, "USD")}}, currency.Units{})
	if err != nil || !strings.HasSuffix(early, "It fits now, with $3.00 left to spend, and later it would not.") {
		t.Errorf("%q, %v", early, err)
	}
	for _, p := range []planning.Purchase{{State: "new", Price: &price}, {State: planning.PurchaseFits, Price: &price, Lines: []planning.Line{{Kind: "new"}}}} {
		if got, err := purchaseWords(p, currency.Units{}); got != "" || !errors.Is(err, kernel.ErrInternal) {
			t.Errorf("%q, %v", got, err)
		}
	}
}

// PriceTool formats amounts with the TwoDecimals units of the household it works on, not the global app state.
func TestThePriceToolUsesItsHouseholdsTwoDecimals(t *testing.T) {
	app, h := emptyHost(t)
	today := h.Kernel.Today()
	if _, err := h.Kernel.Do(t.Context(), kernel.Command{Name: "test.two-decimals", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
		now, err := kernel.Settings(tx)
		if err != nil {
			return err
		}
		now.BaseCurrency, now.FXRates, now.TwoDecimals = "KRW", nil, currency.Units{"KRW"}
		return kernel.PutSettings(tx, now)
	}}); err != nil {
		t.Fatal(err)
	}
	if err := app.PutAccount(domain.Account{
		ID: "savings", Name: "Savings", Type: domain.TypeSavings, Class: domain.ClassAsset,
		Currency: "KRW", OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared,
		OpeningBalance: money.New(500_00, "KRW"), BalanceAsOf: today,
	}); err != nil {
		t.Fatal(err)
	}
	got, err := PriceTool(t.Context(), h, json.RawMessage(`{"amount":"123.45"}`))
	if err != nil {
		t.Fatalf("PriceTool: %v", err)
	}
	if !strings.Contains(got, "₩123.45") || !strings.Contains(got, "₩376.55 is left to spend.") {
		t.Errorf("got %q, want ₩123.45 price and ₩376.55 left using household TwoDecimals", got)
	}
}
