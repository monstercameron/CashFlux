// SPDX-License-Identifier: MIT

package transactions_test

import (
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/integrity"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/kernel/transactions"
	"github.com/monstercameron/CashFlux/internal/money"
)

func reviewRowIDs(rows []transactions.ReviewRow) []string {
	out := make([]string, len(rows))
	for i, r := range rows {
		out[i] = r.ID
	}
	return out
}

func reviewRowPayees(rows []transactions.ReviewRow) []string {
	out := make([]string, len(rows))
	for i, r := range rows {
		out[i] = r.Payee
	}
	return out
}

func TestReviewRowsOrderAndMetadata(t *testing.T) {
	f, api := household(t)
	// Give Whole Foods a second waiting transaction on a different account and for a specific member.
	w5 := spent("whole-5", "Whole Foods", "", day(17), 19_00)
	w5.AccountID = "card"
	w5.SetOwners([]string{"ana"})
	broken := record(t, f, kernel.Transactions, "split")
	broken.ID, broken.Amount = "broken", usd(-101_00)
	kerneltest.Seed(t, f, kernel.Transactions, w5, broken,
		spent("cafe-2", "Cafe Paris", "", day(15), 4_00),
		spent("cafe-3", "Cafe Paris", "", day(16), 5_00))
	f.Broken("review shows unbalanced split", integrity.CheckTransferOrphan, integrity.CheckSplitSum)

	r := review(t, api, everything)
	same(t, "flags", []bool{r.SeveralPayments, r.Members}, []bool{true, true})
	same(t, "counts", []int{r.ShopCount, r.Skipped, len(r.Rows)}, []int{8, 0, 8})
	// Tier order stays fixed even with Down=true on SortUsual.
	down := everything
	down.Down = true
	same(t, "usual ignores down", reviewRowIDs(review(t, api, down).Rows), reviewRowIDs(r.Rows))

	gotTiers := make([]transactions.TierKind, len(r.Rows))
	for i, row := range r.Rows {
		gotTiers[i] = row.Tier
	}
	same(t, "tiers in order", gotTiers, []transactions.TierKind{
		transactions.TierSure, transactions.TierUnsure,
		transactions.TierOpen, transactions.TierOpen, transactions.TierOpen,
		transactions.TierTransfer, transactions.TierBroken, transactions.TierBroken,
	})

	whole := r.Rows[0]
	same(t, "whole accounts", whole.Accounts, []string{"Checking", "Visa"})
	same(t, "whole members", []any{whole.ForOthers, whole.Members}, []any{true, []string{"Ana"}})
	same(t, "whole txns", len(whole.Transactions), 2)

	brokenRow := r.Rows[7]
	same(t, "broken row", []bool{brokenRow.Unbalanced, brokenRow.Loose != nil}, []bool{true, true})
	same(t, "broken loose", *brokenRow.Loose, usd(1_00))
}

func TestReviewRowsSortsAndTies(t *testing.T) {
	f, api := household(t)
	// Seed a shop in CHF (no exchange rate) and two shops tying on day.
	franc := spent("franc", "Alpine", "", day(14), 0)
	franc.AccountID, franc.Amount = "swiss", money.New(-50_00, "CHF")
	alpha := spent("alpha", "Alpha", "", day(14), 10_00)
	alpha.AccountID = "card"
	alpha.SetOwners([]string{"ben"})
	zeta := spent("zeta", "Zeta", "", day(14), 10_00)
	zeta.SetOwners([]string{"ana"})
	kerneltest.Seed(t, f, kernel.Transactions, franc, alpha, zeta)
	f.Broken("household has lone transfer", integrity.CheckTransferOrphan)

	cases := []struct {
		name  string
		sort  transactions.Sort
		down  bool
		check func(t *testing.T, rows []transactions.ReviewRow)
	}{
		{"payee asc", transactions.SortPayee, false, func(t *testing.T, rows []transactions.ReviewRow) {
			names := reviewRowPayees(rows)
			same(t, "first", names[0], "Alpha")
			same(t, "last", names[len(names)-1], "Zeta")
		}},
		{"payee desc", transactions.SortPayee, true, func(t *testing.T, rows []transactions.ReviewRow) {
			names := reviewRowPayees(rows)
			same(t, "first", names[0], "Zeta")
			same(t, "last", names[len(names)-1], "Alpha")
		}},
		{"amount asc missing last", transactions.SortAmount, false, func(t *testing.T, rows []transactions.ReviewRow) {
			same(t, "last missing rate", rows[len(rows)-1].Payee, "Alpine")
			same(t, "missing list", rows[len(rows)-1].Total.Missing, []string{"CHF"})
		}},
		{"amount desc missing last", transactions.SortAmount, true, func(t *testing.T, rows []transactions.ReviewRow) {
			same(t, "last missing rate", rows[len(rows)-1].Payee, "Alpine")
			same(t, "first largest positive", rows[0].Payee, "Payment")
		}},
		{"category asc empty last", transactions.SortCategory, false, func(t *testing.T, rows []transactions.ReviewRow) {
			// Only Whole Foods has a suggestion (Groceries); empty categories stay last.
			same(t, "first suggested", rows[0].Payee, "Whole Foods")
			if rows[len(rows)-1].Suggested != nil {
				t.Errorf("last row unexpectedly has suggestion: %+v", rows[len(rows)-1].Suggested)
			}
		}},
		{"category desc empty last", transactions.SortCategory, true, func(t *testing.T, rows []transactions.ReviewRow) {
			same(t, "first suggested", rows[0].Payee, "Whole Foods")
			if rows[len(rows)-1].Suggested != nil {
				t.Errorf("last row unexpectedly has suggestion: %+v", rows[len(rows)-1].Suggested)
			}
		}},
		{"account asc", transactions.SortAccount, false, func(t *testing.T, rows []transactions.ReviewRow) {
			same(t, "first account", rows[0].Accounts[0], "Checking")
			same(t, "last account", rows[len(rows)-1].Accounts[0], "Visa")
		}},
		{"account desc", transactions.SortAccount, true, func(t *testing.T, rows []transactions.ReviewRow) {
			same(t, "first account", rows[0].Accounts[0], "Visa")
		}},
		{"member asc empty last", transactions.SortMember, false, func(t *testing.T, rows []transactions.ReviewRow) {
			same(t, "first", rows[0].Members, []string{"Ana"})
			same(t, "second", rows[1].Members, []string{"Ben"})
			if rows[len(rows)-1].ForOthers {
				t.Error("last row unexpectedly has ForOthers")
			}
		}},
		{"member desc empty last", transactions.SortMember, true, func(t *testing.T, rows []transactions.ReviewRow) {
			same(t, "first", rows[0].Members, []string{"Ben"})
			same(t, "second", rows[1].Members, []string{"Ana"})
			if rows[len(rows)-1].ForOthers {
				t.Error("last row unexpectedly has ForOthers")
			}
		}},
		{"day asc tie break by payee", transactions.SortDay, false, func(t *testing.T, rows []transactions.ReviewRow) {
			var day14 []string
			for _, row := range rows {
				if row.To.Equal(day(14)) {
					day14 = append(day14, row.Payee)
				}
			}
			same(t, "day 14 ties", day14, []string{"Alpha", "Alpine", "Payment", "Xj99", "Zeta"})
		}},
		{"day desc", transactions.SortDay, true, func(t *testing.T, rows []transactions.ReviewRow) {
			same(t, "newest", rows[0].Payee, "Whole Foods")
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			v := everything
			v.Sort, v.Down = tc.sort, tc.down
			tc.check(t, review(t, api, v).Rows)
		})
	}
}

func TestReviewRowsPaging(t *testing.T) {
	f, api := household(t)
	f.Broken("household has lone transfer", integrity.CheckTransferOrphan)
	all := review(t, api, everything)
	if all.ShopCount < 5 || len(all.Rows) != all.ShopCount {
		t.Fatalf("expected unpaged rows >= 5, got ShopCount=%d len=%d", all.ShopCount, len(all.Rows))
	}

	v := everything
	v.Limit, v.Skip = 2, 0
	p1 := review(t, api, v)
	same(t, "page 1", []any{p1.ShopCount, p1.Skipped, len(p1.Rows)}, []any{all.ShopCount, 0, 2})
	same(t, "page 1 ids", reviewRowIDs(p1.Rows), reviewRowIDs(all.Rows[:2]))
	// Tiers stays unpaged.
	tierShops := 0
	for _, tier := range p1.Tiers {
		tierShops += len(tier.Merchants)
	}
	same(t, "tiers unpaged", tierShops, all.ShopCount)

	v.Skip = 2
	p2 := review(t, api, v)
	same(t, "page 2", []any{p2.ShopCount, p2.Skipped, len(p2.Rows)}, []any{all.ShopCount, 2, 2})
	same(t, "page 2 ids", reviewRowIDs(p2.Rows), reviewRowIDs(all.Rows[2:4]))

	// Skip past the end clamps to the last page.
	v.Skip = 99
	last := review(t, api, v)
	if last.Skipped >= all.ShopCount || len(last.Rows) == 0 {
		t.Errorf("past end: skipped=%d len=%d total=%d", last.Skipped, len(last.Rows), all.ShopCount)
	}
}

// A subcategory without a glyph of its own shows the one of the category above it.
func TestRowsSayWhichGlyphTheirCategoryHas(t *testing.T) {
	f := kerneltest.New(t)
	kerneltest.Seed(t, f, kernel.Accounts, domain.Account{ID: "checking", Name: "Checking", Type: domain.TypeChecking, Class: domain.ClassAsset, Currency: "USD"})
	kerneltest.Seed(t, f, kernel.Categories,
		domain.Category{ID: "pets", Name: "Our friends", Kind: domain.KindExpense, Icon: "pets"},
		domain.Category{ID: "max", Name: "Max", Kind: domain.KindExpense, ParentID: "pets"})
	kerneltest.Seed(t, f, kernel.Transactions,
		domain.Transaction{ID: "a", AccountID: "checking", CategoryID: "max", Date: day(2), Desc: "Bones", Amount: usd(-5_00)},
		domain.Transaction{ID: "b", AccountID: "checking", Date: day(1), Desc: "Who knows", Amount: usd(-6_00)})
	page, err := transactions.New(f.Kernel).Page(t.Context(), transactions.View{})
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]string{}
	for _, g := range page.Groups {
		for _, r := range g.Rows {
			got[r.ID] = r.CategoryIcon
		}
	}
	if got["a"] != "pets" || got["b"] != "" {
		t.Errorf("the glyphs are %v", got)
	}
}
