// SPDX-License-Identifier: MIT

package categories_test

import (
	"errors"
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/categories"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/money"
)

func TestGarbageCategoryNamesAndIDs(t *testing.T) {
	ctx := t.Context()
	f, api := empty(t)
	kerneltest.Seed(t, f, kernel.Categories, spending("food", "Food", ""))

	// Zero-width space collides with existing "Food".
	if _, err := api.Add(ctx, categories.Draft{ID: "zw", Name: "Fo\u200bod", Kind: categories.Spending}); !errors.Is(err, kernel.ErrInvalid) {
		t.Fatalf("zero-width duplicate Add err = %v, want ErrInvalid", err)
	}

	// BiDi override is stripped so the stored name cannot visually spoof "FOOD".
	if _, err := api.Add(ctx, categories.Draft{ID: "rlo", Name: "\u202eDOOF", Kind: categories.Spending}); err != nil {
		t.Fatalf("RLO Add err = %v", err)
	}
	rlo, err := api.Category(ctx, "rlo")
	if err != nil {
		t.Fatal(err)
	}
	if rlo.Name != "DOOF" {
		t.Fatalf("RLO stored name = %q, want %q", rlo.Name, "DOOF")
	}

	// Invalid UTF-8 is refused instead of silently turned into U+FFFD.
	if _, err := api.Add(ctx, categories.Draft{ID: "badutf", Name: "\xff\xfe", Kind: categories.Spending}); !errors.Is(err, kernel.ErrInvalid) {
		t.Fatalf("invalid UTF-8 Add err = %v, want ErrInvalid", err)
	}

	// Empty ID on Add returns ErrInvalid, never ErrInternal.
	if _, err := api.Add(ctx, categories.Draft{ID: "", Name: "NoID", Kind: categories.Spending}); !errors.Is(err, kernel.ErrInvalid) {
		t.Fatalf("empty ID Add err = %v, want ErrInvalid", err)
	}

	// Empty NewID on Merge into a new category returns ErrInvalid, never ErrInternal.
	food, err := api.Category(ctx, "food")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := api.Merge(ctx, categories.Merge{
		FromID: "food", Stamp: food.Stamp, Into: categories.MergeTarget{NewName: "Other"}, NewID: "",
	}); !errors.Is(err, kernel.ErrInvalid) {
		t.Fatalf("empty NewID Merge err = %v, want ErrInvalid", err)
	}

	// Invalid UTF-8 on Merge into a new category is refused with ErrInvalid.
	if _, err := api.Merge(ctx, categories.Merge{
		FromID: "food", Stamp: food.Stamp, Into: categories.MergeTarget{NewName: "\xff\xfe"}, NewID: "bad2",
	}); !errors.Is(err, kernel.ErrInvalid) {
		t.Fatalf("invalid UTF-8 Merge err = %v, want ErrInvalid", err)
	}

	// Invalid UTF-8 in ID / NewID returns ErrInvalid, never ErrInternal.
	if _, err := api.Add(ctx, categories.Draft{ID: "\xff\xfe", Name: "BadUTF8ID", Kind: categories.Spending}); !errors.Is(err, kernel.ErrInvalid) {
		t.Fatalf("invalid UTF-8 ID Add err = %v, want ErrInvalid", err)
	}
	if _, err := api.Merge(ctx, categories.Merge{
		FromID: "food", Stamp: food.Stamp, Into: categories.MergeTarget{NewName: "NewOne"}, NewID: "\xff\xfe",
	}); !errors.Is(err, kernel.ErrInvalid) {
		t.Fatalf("invalid UTF-8 NewID Merge err = %v, want ErrInvalid", err)
	}

	// Additional invisible format characters cannot spoof duplicate "Food".
	for _, spoof := range []string{"Fo\u200eod", "Fo\u200fod", "Fo\u061cod", "Fo\u2060od", "Fo\u00adod"} {
		if _, err := api.Add(ctx, categories.Draft{ID: "sp", Name: spoof, Kind: categories.Spending}); !errors.Is(err, kernel.ErrInvalid) {
			t.Fatalf("invisible char duplicate %q Add err = %v, want ErrInvalid", spoof, err)
		}
	}

	// TryMerge previews MergeTarget{NewName} even when NewID is omitted.
	kerneltest.Seed(t, f, kernel.Accounts, domain.Account{ID: "chk", Name: "Checking", Currency: "USD"})
	kerneltest.Seed(t, f, kernel.Transactions, domain.Transaction{
		ID: "tx1", AccountID: "chk", Date: today, CategoryID: "food", Amount: money.New(-10_00, "USD"),
	})
	eff, err := api.TryMerge(ctx, categories.Merge{
		FromID: "food", Stamp: food.Stamp, Into: categories.MergeTarget{NewName: "Groceries"},
	})
	if err != nil {
		t.Fatalf("TryMerge without NewID err = %v", err)
	}
	if eff.From != "Food" || eff.Into != "Groceries" || eff.Transactions != 1 {
		t.Fatalf("TryMerge without NewID = %+v, want From=Food Into=Groceries Transactions=1", eff)
	}
}
