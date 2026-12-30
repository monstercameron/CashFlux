// SPDX-License-Identifier: MIT

package categories

import (
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
)

// Report R7-S8-2: categories can save and edit their Need/Want mark in the category form,
// without touching CategoryClass, and income categories clear it.
func TestCategoryNeedFormRoundTrip(t *testing.T) {
	f := kerneltest.New(t)
	api := New(f.Kernel)

	if _, err := api.Add(t.Context(), Draft{ID: "groceries", Name: "Groceries", Kind: Spending, Need: NeedNeed}); err != nil {
		t.Fatal(err)
	}
	form, err := api.Form(t.Context(), "groceries", "")
	if err != nil {
		t.Fatal(err)
	}
	if form.Draft.Need != NeedNeed {
		t.Fatalf("Form.Draft.Need = %q, want need", form.Draft.Need)
	}

	edit := form.Draft
	edit.Need = NeedWant
	if _, err := api.Edit(t.Context(), edit); err != nil {
		t.Fatal(err)
	}
	got := storedCategory(t, f, "groceries")
	if got.Need != domain.NeedWant || got.CategoryClass != "" {
		t.Errorf("after edit: Need=%q Class=%q, want want / empty", got.Need, got.CategoryClass)
	}

	// Income clears Need.
	if _, err := api.Add(t.Context(), Draft{ID: "bonus", Name: "Bonus", Kind: Income, Need: NeedNeed}); err != nil {
		t.Fatal(err)
	}
	if bonus := storedCategory(t, f, "bonus"); bonus.Need != domain.NeedUnset {
		t.Errorf("income Need = %q, want unset", bonus.Need)
	}

	// Invalid value is refused.
	if _, err := api.Add(t.Context(), Draft{ID: "bad", Name: "Bad", Kind: Spending, Need: Need("bogus")}); err == nil {
		t.Errorf("expected invalid Need to be refused")
	}
}

func storedCategory(t *testing.T, f *kerneltest.Fixture, id string) domain.Category {
	t.Helper()
	for _, c := range kerneltest.All(t, f, kernel.Categories) {
		if c.ID == id {
			return c
		}
	}
	t.Fatalf("category %q not found", id)
	return domain.Category{}
}
