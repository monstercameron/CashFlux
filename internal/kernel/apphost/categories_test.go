// SPDX-License-Identifier: MIT

package apphost

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/categories"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/money"
)

// The totals on Categories are those of formal/lean/generate/Categories.lean, for categories in
// categories with spending and money back in them.
func TestTotalsOfCategoriesMatchTheProof(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("..", "..", "..", "formal", "lean", "vectors", "category-totals.tsv"))
	if err != nil {
		t.Fatal(err)
	}
	rows := strings.Split(strings.TrimSpace(string(raw)), "\n")
	if len(rows) < 100 {
		t.Fatalf("only %d rows", len(rows))
	}
	for i, line := range rows {
		fields := strings.Split(strings.TrimSpace(line), "\t")
		above, own, want := integers(t, fields[0]), integers(t, fields[1]), integers(t, fields[2])
		page := categoriesWith(t, above, own)
		var check func([]categories.Category)
		check = func(list []categories.Category) {
			for _, c := range list {
				got := c.Total.Amount.Amount
				if c.Activity == categories.CameBack {
					got = -got
				}
				if id, err := strconv.Atoi(c.ID); err != nil || got != want[id] {
					t.Fatalf("line %d, category %s: %d, want %v, %v", i+1, c.ID, got, want, err)
				}
				check(c.In)
			}
		}
		check(page.Spending.Categories)
	}
}

// categoriesWith returns the page of a household with what is filed in each category. Money back is
// a line of a receipt that comes to something spent.
func categoriesWith(t *testing.T, above, own []int64) categories.Page {
	t.Helper()
	f := kerneltest.New(t)
	kerneltest.Seed(t, f, kernel.Accounts, domain.Account{ID: "bank", Name: "Bank", Currency: "USD"})
	day := time.Date(2026, time.March, 2, 0, 0, 0, 0, time.UTC)
	receipt := domain.Transaction{ID: "receipt", AccountID: "bank", Date: day, Amount: money.New(-1, "USD")}
	rest := int64(-1)
	for i, amount := range own {
		c := domain.Category{ID: strconv.Itoa(i), Name: "Category " + strconv.Itoa(i), Kind: domain.KindExpense}
		if above[i] >= 0 {
			c.ParentID = strconv.FormatInt(above[i], 10)
		}
		kerneltest.Seed(t, f, kernel.Categories, c)
		switch {
		case amount > 0:
			kerneltest.Seed(t, f, kernel.Transactions, domain.Transaction{ID: c.ID, AccountID: "bank", Date: day, CategoryID: c.ID, Amount: money.New(-amount, "USD")})
		case amount < 0:
			receipt.Splits = append(receipt.Splits, domain.CategorySplit{CategoryID: c.ID, Amount: money.New(-amount, "USD")})
			rest += amount
		}
	}
	if len(receipt.Splits) > 0 {
		receipt.Splits = append(receipt.Splits, domain.CategorySplit{Amount: money.New(rest, "USD")})
		kerneltest.Seed(t, f, kernel.Transactions, receipt)
	}
	page, err := categories.New(f.Kernel).Page(t.Context(), categories.View{})
	if err != nil {
		t.Fatal(err)
	}
	return page
}

func integers(t *testing.T, text string) []int64 {
	t.Helper()
	var out []int64
	for field := range strings.SplitSeq(text, ",") {
		n, err := strconv.ParseInt(field, 10, 64)
		if err != nil {
			t.Fatal(err)
		}
		out = append(out, n)
	}
	return out
}
