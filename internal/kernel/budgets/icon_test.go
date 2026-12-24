// SPDX-License-Identifier: MIT

package budgets_test

import (
	"slices"
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/budgets"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
)

func TestWhyCountIconsIncludesInheritedParentAndEmptyForTags(t *testing.T) {
	f, api := household(t)
	kerneltest.Seed(t, f, kernel.Categories,
		domain.Category{ID: "parent-cat", Name: "Transport", Kind: domain.KindExpense, Icon: "car"},
		domain.Category{ID: "child-cat", Name: "Blue zone", Kind: domain.KindExpense, ParentID: "parent-cat"},
	)
	draft := budgets.Draft{
		ID:          "mixed-budget",
		Name:        "Mixed",
		OwnerID:     budgets.Shared,
		CategoryIDs: []string{"travel", "child-cat"},
		Tags:        []string{"commute"},
		Period:      budgets.Monthly,
		Amount:      usd(30000),
	}
	if _, err := api.Add(t.Context(), draft); err != nil {
		t.Fatal(err)
	}
	why, err := api.Why(t.Context(), "mixed-budget", date(3, 15))
	if err != nil {
		t.Fatal(err)
	}
	wantCounts := []string{"Travel", "Blue zone", "commute"}
	if !slices.Equal(why.Counts, wantCounts) {
		t.Fatalf("Counts = %v, want %v", why.Counts, wantCounts)
	}
	wantIcons := []string{"travel", "car", ""}
	if !slices.Equal(why.CountIcons, wantIcons) {
		t.Fatalf("CountIcons = %v, want %v", why.CountIcons, wantIcons)
	}
}

func TestPageLineIconInheritsParentAndEmptyForTagsOnly(t *testing.T) {
	f, api := household(t)
	kerneltest.Seed(t, f, kernel.Categories,
		domain.Category{ID: "parent-cat", Name: "Transport", Kind: domain.KindExpense, Icon: "car"},
		domain.Category{ID: "child-cat", Name: "Blue zone", Kind: domain.KindExpense, ParentID: "parent-cat"},
	)
	for _, draft := range []budgets.Draft{
		{ID: "inherited", Name: "Inherited", OwnerID: budgets.Shared, CategoryIDs: []string{"child-cat"}, Period: budgets.Monthly, Amount: usd(10000)},
		{ID: "tag-only", Name: "Tag only", OwnerID: budgets.Shared, Tags: []string{"trip"}, Period: budgets.Monthly, Amount: usd(10000)},
	} {
		if _, err := api.Add(t.Context(), draft); err != nil {
			t.Fatal(err)
		}
	}
	page, err := api.Page(t.Context(), budgets.View{From: date(3, 1), To: date(3, 31)})
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]string{}
	for _, l := range page.Budgets {
		got[l.ID] = l.Icon
	}
	if got["inherited"] != "car" {
		t.Errorf("inherited line Icon = %q, want %q", got["inherited"], "car")
	}
	if got["tag-only"] != "" {
		t.Errorf("tag-only line Icon = %q, want empty", got["tag-only"])
	}
}
