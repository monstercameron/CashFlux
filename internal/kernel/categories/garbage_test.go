// SPDX-License-Identifier: MIT

package categories_test

import (
	"errors"
	"testing"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/categories"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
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
}
