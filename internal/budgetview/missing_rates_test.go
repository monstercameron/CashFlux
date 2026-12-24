// SPDX-License-Identifier: MIT

package budgetview

import (
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/budgeting"
	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
)

func TestMissingRateCurrenciesAndUnratedIncome(t *testing.T) {
	rates := currency.Rates{Base: "USD"}
	_, chfErr := rates.Convert(money.New(100, "CHF"), "USD")
	_, eurErr := rates.Convert(money.New(100, "EUR"), "USD")
	got := MissingRateCurrencies([]budgeting.ViewIssue{
		{Err: eurErr},
		{Err: chfErr},
		{Err: eurErr},
		{Err: fmt.Errorf("unrelated")},
	})
	if !slices.Equal(got, []string{"CHF", "EUR"}) {
		t.Fatalf("MissingRateCurrencies = %v, want [CHF EUR]", got)
	}

	start := time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC)
	end := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	txns := []domain.Transaction{
		{ID: "usd", Date: start.AddDate(0, 0, 2), Amount: money.New(400000, "USD")},
		{ID: "eur", Date: start.AddDate(0, 0, 5), Amount: money.New(50000, "EUR")},
		{ID: "exp", Date: start.AddDate(0, 0, 6), Amount: money.New(-2000, "GBP")},
		{ID: "old", Date: start.AddDate(0, 0, -1), Amount: money.New(10000, "JPY")},
	}
	incomeMissing := UnratedIncomeCurrencies(txns, start, end, rates)
	if !slices.Equal(incomeMissing, []string{"EUR"}) {
		t.Fatalf("UnratedIncomeCurrencies = %v, want [EUR]", incomeMissing)
	}
}
