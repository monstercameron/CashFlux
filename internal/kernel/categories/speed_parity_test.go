// SPDX-License-Identifier: MIT

package categories_test

import (
	"reflect"
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/categories"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/money"
)

func TestCategoryDetailsAndMissingParity(t *testing.T) {
	f, api := household(t)
	kerneltest.Seed(t, f, kernel.Accounts,
		domain.Account{ID: "chk", Name: "Checking", Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "USD"},
		domain.Account{ID: "arch", Name: "Old", Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "USD", Archived: true},
		domain.Account{ID: "chf", Name: "Swiss", Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "CHF"},
	)
	kerneltest.Seed(t, f, kernel.Categories,
		domain.Category{ID: "food", Name: "Food", Kind: domain.KindExpense, Deductible: true},
		domain.Category{ID: "groceries", Name: "Groceries", Kind: domain.KindExpense, ParentID: "food"},
	)
	kerneltest.Seed(t, f, kernel.Transactions,
		domain.Transaction{ID: "t1", AccountID: "chk", CategoryID: "groceries", Date: today, Amount: money.New(-4000, "USD")},
		domain.Transaction{ID: "t2", AccountID: "chk", CategoryID: "groceries", Date: today, Amount: money.New(1000, "USD")}, // refund
		domain.Transaction{ID: "t3", AccountID: "arch", CategoryID: "food", Date: today.AddDate(0, -1, 0), Amount: money.New(-2000, "USD")},
		domain.Transaction{ID: "t4", AccountID: "chk", TransferAccountID: "arch", TransferGroupID: "xf1", Date: today, Amount: money.New(-5000, "USD")},
		domain.Transaction{ID: "t4-to", AccountID: "arch", TransferAccountID: "chk", TransferGroupID: "xf1", Date: today, Amount: money.New(5000, "USD")},
		domain.Transaction{ID: "t5", AccountID: "chk", CategoryID: "food", Date: today.AddDate(0, 0, 5), Amount: money.New(-9999, "USD")}, // future
		domain.Transaction{ID: "t6", AccountID: "chf", CategoryID: "food", Date: today, Amount: money.New(-1500, "CHF")},                  // no rate
		domain.Transaction{ID: "t7", AccountID: "chk", CategoryID: "food", Date: today, Amount: money.New(-1000, "USD"), Splits: []domain.CategorySplit{
			{CategoryID: "food", Amount: money.New(-600, "USD")},
			{CategoryID: "groceries", Amount: money.New(-400, "USD")},
		}},
		domain.Transaction{ID: "t8", AccountID: "chk", CategoryID: "gone-used", Date: today, Amount: money.New(-300, "USD")},
	)
	f.Store.Write(t, "appkv", "regularSpendOverrides.v1", `{"essentialCategoryIds":["gone-used","gone-unused"]}`)

	page, err := api.Page(t.Context(), categories.View{})
	if err != nil {
		t.Fatal(err)
	}
	var wantFood categories.Category
	for _, c := range page.Spending.Categories {
		if c.ID == "food" {
			wantFood = c
		}
	}
	got, err := api.Category(t.Context(), "food")
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got.Category, wantFood) {
		t.Fatalf("Category(food) mismatch:\n got=%+v\nwant=%+v", got.Category, wantFood)
	}
	missing, err := api.Missing(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	type missingKey struct {
		kind categories.UseKind
		id   string
	}
	repairable := map[missingKey]bool{}
	for _, ref := range missing {
		repairable[missingKey{ref.Kind, ref.CategoryID}] = ref.Repairable
	}
	if repairable[missingKey{categories.UsedByEssentials, "gone-used"}] || !repairable[missingKey{categories.UsedByEssentials, "gone-unused"}] || !repairable[missingKey{categories.UsedByTransactions, "gone-used"}] {
		t.Fatalf("Missing repairable mismatch: %+v", repairable)
	}
	// Verify deductible Tax.Sum matches this year's net spending on food (own lines only).
	// household() seeds row("self", today, "food", -40); t3 (-2000) is prior month; t5 is future; t6 has no CHF rate; t7 split has -600 on food.
	wantTax := int64(640)
	if today.AddDate(0, -1, 0).Year() == today.Year() {
		wantTax += 2000
	}
	if got.Tax == nil || !got.Tax.Deductible || got.Tax.Sum == nil || got.Tax.Sum.Amount.Amount != wantTax {
		t.Fatalf("Category(food) Tax mismatch: got=%+v sum=%+v want=%d", got.Tax, got.Tax.Sum, wantTax)
	}
}
