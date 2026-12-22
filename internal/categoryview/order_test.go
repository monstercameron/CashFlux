// SPDX-License-Identifier: MIT

package categoryview

import (
	"math/rand/v2"
	"reflect"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
)

// The facts of a period depend neither on the order in which the transactions and the links are read,
// nor on the time zone of the device. Two categories have the same amount here, so that the one named
// as the largest cannot change from one look to the next.
func TestPreparePeriodDoesNotDependOnOrderOrTimeZone(t *testing.T) {
	start := time.Date(2026, 8, 1, 0, 0, 0, 0, time.UTC)
	end := start.AddDate(0, 1, 0)
	spend := func(id, category string, day time.Time, minor int64, lines ...domain.CategorySplit) domain.Transaction {
		return domain.Transaction{ID: id, Date: day, CategoryID: category, Amount: money.New(minor, "USD"), Splits: lines}
	}
	line := func(category string, minor int64) domain.CategorySplit {
		return domain.CategorySplit{CategoryID: category, Amount: money.New(minor, "USD")}
	}
	transactions := []domain.Transaction{
		spend("first-day", "rent", start, -5000),
		spend("last-day", "food", end.AddDate(0, 0, -1), -9000, line("food", -4000), line("", -5000)),
		spend("day-before", "food", start.AddDate(0, 0, -1), -100),
		spend("day-after", "food", end, -100),
		spend("coat", "food", start, -3000),
		spend("coat-back", "food", end, 1000),
		spend("coat-back-2", "food", end, 1000),
		spend("loose", "loose", start, -700, line("food", -200)),
		spend("pay", "salary", start, 8000, line("salary", 4000), line("bonus", 4000)),
	}
	links := []domain.TxnLink{
		{ID: "one", Kind: domain.TxnLinkRefundPair, TxnIDs: []string{"coat", "coat-back"}, Amount: money.New(1000, "USD")},
		{ID: "two", Kind: domain.TxnLinkRefundPair, TxnIDs: []string{"coat", "coat-back-2"}, Amount: money.New(1000, "USD")},
	}
	rates := currency.Rates{Base: "USD"}
	want := PreparePeriod(PeriodInput{Transactions: transactions, TxnLinks: links}, start, end, rates)
	if want.TotalSpend != 15700 || want.SpendByCategory["food"] != 5000 || want.SpendByCategory["loose"] != 700 || want.TopSpendCategoryID != "food" {
		t.Fatalf("spending facts = %+v", want)
	}

	here := time.Local
	defer func() { time.Local = here }()
	for _, hours := range []int{-11, -5, 0, 14} {
		time.Local = time.FixedZone("there", hours*3600)
		for seed := range uint64(25) {
			order := rand.New(rand.NewPCG(seed, 1))
			order.Shuffle(len(transactions), func(i, j int) { transactions[i], transactions[j] = transactions[j], transactions[i] })
			order.Shuffle(len(links), func(i, j int) { links[i], links[j] = links[j], links[i] })
			if got := PreparePeriod(PeriodInput{Transactions: transactions, TxnLinks: links}, start, end, rates); !reflect.DeepEqual(got, want) {
				t.Fatalf("at UTC%+d, order %d: %+v, want %+v", hours, seed, got, want)
			}
		}
	}
}
