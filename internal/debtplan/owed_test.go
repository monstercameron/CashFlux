// SPDX-License-Identifier: MIT

package debtplan

import (
	"math"
	"reflect"
	"testing"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
)

func TestOwedIsInTheBaseCurrency(t *testing.T) {
	debt := func(id, code string, balance, payment int64) domain.Account {
		return domain.Account{ID: id, Name: id, Type: domain.TypeCreditCard, Currency: code,
			OpeningBalance: money.New(balance, code), MinPayment: money.New(payment, code)}
	}
	archived := debt("archived", "USD", -100, 10)
	archived.Archived = true
	savings := debt("savings", "USD", 100, 0)
	savings.Type = domain.TypeSavings
	all := []domain.Account{
		debt("dollars", "USD", -100_000, 5_000),
		debt("euros", "EUR", -100_000, 5_000),
		debt("no payment", "EUR", -200, 0),
		debt("no rate", "GBP", -100_000, 5_000),
		debt("paid off", "GBP", 0, 5_000),
		debt("too large", "USD", math.MinInt64, 0),
		debt("payment too large", "EUR", -100, math.MaxInt64),
		archived, savings,
	}
	debts, from, missing := Owed(all, nil, currency.Rates{Base: "USD", Rates: currency.Quotes(map[string]float64{"EUR": 1.25})})
	want := []Debt{
		{ID: "dollars", Name: "dollars", BalanceMinor: 100_000, MinPaymentMinor: 5_000},
		{ID: "euros", Name: "euros", BalanceMinor: 125_000, MinPaymentMinor: 6_250},
		{ID: "no payment", Name: "no payment", BalanceMinor: 250},
	}
	if !reflect.DeepEqual(debts, want) {
		t.Errorf("debts = %+v, want %+v", debts, want)
	}
	if len(from) != 3 || from[1].ID != "euros" {
		t.Errorf("accounts = %+v", from)
	}
	if want := []string{"no rate", "too large", "payment too large"}; !reflect.DeepEqual(missing, want) {
		t.Errorf("missing = %q, want %q", missing, want)
	}
}
