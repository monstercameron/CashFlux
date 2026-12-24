// SPDX-License-Identifier: MIT

package kernelread_test

import (
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernelread"
	"github.com/monstercameron/CashFlux/internal/money"
)

func TestHabits(t *testing.T) {
	filed := func(category string, source domain.TxnSource, reviewed bool) domain.Transaction {
		return domain.Transaction{Payee: "Kiosk", CategoryID: category, Amount: money.New(-1, "USD"), Source: source, Reviewed: reviewed}
	}
	typed, app, seen := filed("fun", domain.TxnSourceManual, true), filed("fun", domain.TxnSourceImported, false), filed("fun", domain.TxnSourceImported, true)
	food, back, filledIn := filed("food", domain.TxnSourceManual, true), filed("pay", domain.TxnSourceManual, true), filed("fun", domain.TxnSourceManual, false)
	back.Amount = money.New(1, "USD")
	refused := filed("", domain.TxnSourceImported, false)
	refused.Filing = domain.FilingRefused
	split, moved := typed, typed
	split.Splits, moved.TransferAccountID = []domain.CategorySplit{{CategoryID: "food"}}, "savings"
	for name, test := range map[string]struct {
		past []domain.Transaction
		want kernelread.Habit
	}{
		"nothing":              {},
		"a person three times": {[]domain.Transaction{typed, seen, typed}, kernelread.Habit{CategoryID: "fun", Count: 3, Sure: true}},
		"a person twice":       {[]domain.Transaction{typed, seen, app, app}, kernelread.Habit{CategoryID: "fun", Count: 4}},
		"filled in by the app": {[]domain.Transaction{typed, typed, filledIn}, kernelread.Habit{CategoryID: "fun", Count: 3}},
		"a second category":    {[]domain.Transaction{typed, typed, typed, typed, food}, kernelread.Habit{CategoryID: "fun", Count: 4}},
		"taken out":            {[]domain.Transaction{typed, typed, typed, refused}, kernelread.Habit{CategoryID: "fun", Count: 3}},
		"one more waits":       {[]domain.Transaction{typed, typed, typed, filed("", domain.TxnSourceManual, true)}, kernelread.Habit{CategoryID: "fun", Count: 3, Sure: true}},
		"half and half":        {[]domain.Transaction{typed, food}, kernelread.Habit{}},
		"other kinds":          {[]domain.Transaction{typed, back, split, moved, filed("gone", "", true)}, kernelread.Habit{CategoryID: "fun", Count: 1}},
	} {
		habits := kernelread.NewHabits(test.past, []domain.Category{{ID: "fun"}, {ID: "food"}, {ID: "pay"}}, func(t domain.Transaction) string { return t.Payee })
		got, ok := habits.Of(domain.Transaction{Payee: "Kiosk", Amount: money.New(-9, "USD")})
		if got != test.want || ok != (test.want.Count > 0) {
			t.Errorf("%s: got %+v %v, want %+v", name, got, ok, test.want)
		}
		if _, ok := habits.Of(domain.Transaction{Amount: money.New(-9, "USD")}); ok {
			t.Errorf("%s: a payment without a payee has a habit", name)
		}
	}
}
