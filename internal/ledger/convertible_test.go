// SPDX-License-Identifier: MIT

package ledger

import (
	"slices"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
)

func TestConvertibleLeavesOutWhatHasNoRateAndSaysSo(t *testing.T) {
	rates := currency.Rates{Base: "USD", Rates: currency.Quotes(map[string]float64{"EUR": 2, "GBP": 0})}
	accounts := []domain.Account{
		{ID: "dollars", Currency: "USD"}, {ID: "euros", Currency: "EUR"}, {ID: "yen", Currency: "JPY"},
		{ID: "pounds", Currency: "GBP"}, {ID: "old", Currency: "JPY", Archived: true},
		{ID: "left out", Currency: "CHF", ExcludeFromNetWorth: true},
	}
	kept, missing := Convertible(accounts, rates)
	if len(kept) != 2 || kept[0].ID != "dollars" || kept[1].ID != "euros" || !slices.Equal(missing, []string{"GBP", "JPY"}) {
		t.Fatalf("kept %v, missing %v", kept, missing)
	}

	day := func(d int) time.Time { return time.Date(2026, 3, d, 0, 0, 0, 0, time.UTC) }
	spent := func(id, code string, d int, amount int64) domain.Transaction {
		return domain.Transaction{ID: id, Date: day(d), Amount: money.New(amount, code)}
	}
	moved := spent("moved", "CHF", 5, -5)
	moved.TransferAccountID = "euros"
	transactions, missing := ConvertibleBetween([]domain.Transaction{
		spent("before", "JPY", 1, -5), spent("first", "USD", 2, -5), spent("yen", "JPY", 5, -5), moved,
		spent("nothing", "GBP", 5, 0), spent("last", "EUR", 9, 5), spent("after", "USD", 10, 5),
	}, rates, day(2), day(10))
	if len(transactions) != 2 || transactions[0].ID != "first" || transactions[1].ID != "last" || !slices.Equal(missing, []string{"JPY"}) {
		t.Fatalf("kept %v, missing %v", transactions, missing)
	}
}
