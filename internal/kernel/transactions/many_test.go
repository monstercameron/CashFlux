// SPDX-License-Identifier: MIT

package transactions_test

import (
	"fmt"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/kernel/transactions"
)

// What has not cleared has its own total, also together with another filter, and with what has cleared it
// comes to everything.
func TestTotalOfWhatHasNotCleared(t *testing.T) {
	f, api := household(t)
	jan := func(id, category string, d int, minor int64, cleared bool) domain.Transaction {
		out := spent(id, "Shop "+id, category, on(time.January, d), minor)
		out.Cleared = cleared
		return out
	}
	split := jan("both", "", 9, 30_00, false)
	split.Splits = []domain.CategorySplit{{CategoryID: "groceries", Amount: usd(-20_00)}, {CategoryID: "fun", Amount: usd(-10_00)}}
	away := jan("away", "", 10, 75_00, false)
	away.TransferAccountID = "savings"
	there := jan("there", "", 10, -75_00, false)
	there.AccountID, there.TransferAccountID = "savings", "checking"
	kerneltest.Seed(t, f, kernel.Transactions, jan("milk", "groceries", 5, 12_34, false), jan("bread", "groceries", 6, 50_00, true),
		jan("gig", "pay", 7, -200_00, false), jan("wage", "pay", 8, -1000_00, true), split, away, there)

	january := transactions.Time{Kind: transactions.Month, From: on(time.January, 1)}
	tests := map[string]struct {
		view            transactions.View
		rows            []string
		spent, in, move int64
	}{
		"open":              {transactions.View{State: transactions.Uncleared}, []string{"away", "both", "gig", "milk"}, 42_34, 200_00, 75_00},
		"cleared":           {transactions.View{State: transactions.Cleared}, []string{"wage", "bread"}, 50_00, 1000_00, 0},
		"together":          {transactions.View{}, []string{"away", "both", "wage", "gig", "bread", "milk"}, 92_34, 1200_00, 75_00},
		"open groceries":    {transactions.View{State: transactions.Uncleared, CategoryIDs: []string{"groceries"}}, []string{"both", "milk"}, 32_34, 0, 0},
		"cleared groceries": {transactions.View{State: transactions.Cleared, CategoryIDs: []string{"groceries"}}, []string{"bread"}, 50_00, 0, 0},
		"open and in":       {transactions.View{State: transactions.Uncleared, Flow: transactions.In}, []string{"gig"}, 0, 200_00, 0},
	}
	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			test.view.Time = january
			p := page(t, api, test.view)
			same(t, "rows", rowIDs(p), test.rows)
			same(t, "spent, in, moved", amounts(p.Answer.Spent, p.Answer.In, p.Answer.Moved), []int64{test.spent, test.in, test.move})
		})
	}
}

// A list of thousands answers for all of them, however few it returns.
func TestThousandsOfRows(t *testing.T) {
	const many, days = 5000, 365
	f, api := household(t)
	// There are 40 shops, named with letters because a number at the end is taken for a reference of the bank.
	// The amounts are $1.00, $1.01 and so on, every tenth of them came in, and the days go round the year.
	all := make([]domain.Transaction, many)
	for i := range all {
		at, minor, category := time.Date(2025, 1, 1+i%days, 0, 0, 0, 0, time.UTC), int64(100+i), "groceries"
		if i%10 == 0 {
			minor, category = -minor, "pay"
		}
		all[i] = spent(fmt.Sprintf("n%04d", i), fmt.Sprintf("Shop %c%c", 'a'+i%40/10, 'a'+i%10), category, at, minor)
	}
	kerneltest.Seed(t, f, kernel.Transactions, all...)
	year := transactions.Time{Kind: transactions.Year, From: time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC)}
	const spentAll, inAll = 117_000_00, 12_975_00

	first := page(t, api, transactions.View{Time: year})
	same(t, "a first page", []any{first.Count, len(rowIDs(first)), first.Left, len(first.IDs)}, []any{many, 50, many - 50, many})
	same(t, "spent, in", amounts(first.Answer.Spent, first.Answer.In), []int64{spentAll, inAll})
	// Each of the last days has 13, so that the fourth is cut after 11.
	same(t, "its days", []any{len(first.Groups), first.Groups[0].ID, first.Groups[3].ID, len(first.Groups[3].Rows), first.Groups[3].Count, first.Groups[3].Left},
		[]any{4, "2025-12-31", "2025-12-28", 11, 13, 2})

	whole := page(t, api, transactions.View{Time: year, Limit: many})
	same(t, "everything", []any{whole.Count, whole.Left, len(whole.Groups)}, []any{many, 0, days})
	same(t, "the same order", whole.IDs, first.IDs)
	same(t, "rows are the ids", rowIDs(whole), whole.IDs)
	seen, sum := map[string]bool{}, int64(0)
	for i, g := range whole.Groups {
		sum += g.Total.Amount.Amount
		if i > 0 && !g.Day.Before(whole.Groups[i-1].Day) {
			t.Fatalf("%s comes after %s", g.ID, whole.Groups[i-1].ID)
		}
		for _, r := range g.Rows {
			seen[r.ID] = true
		}
	}
	same(t, "each once", len(seen), many)
	same(t, "the days add up", sum, int64(inAll-spentAll))

	shop := page(t, api, transactions.View{Time: year, Shop: "Shop ah"})
	same(t, "one shop", []any{shop.Answer.Case, shop.Count, shop.Left, shop.Answer.Spent.Amount}, []any{transactions.FoundSpent, 125, 75, usd(3_233_75)})
	grouped := page(t, api, transactions.View{Time: year, By: transactions.ByCategory})
	same(t, "categories", []any{len(grouped.Groups), grouped.Groups[0].ID, grouped.Groups[0].Count, grouped.Groups[0].Total.Amount, len(grouped.Groups[0].Rows),
		grouped.Groups[1].ID, grouped.Groups[1].Count, grouped.Groups[1].Total.Amount},
		[]any{2, "groceries", 4500, usd(-spentAll), 10, "pay", 500, usd(inAll)})
}
