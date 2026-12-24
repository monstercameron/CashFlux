// SPDX-License-Identifier: MIT

//go:build js && wasm

package screens

import (
	"context"
	"strings"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/categories"
	"github.com/monstercameron/CashFlux/internal/uistate"
)

// changeCategories runs something on the categories in the kernel.
func changeCategories(run func(context.Context, categories.API) error) error {
	host, err := uistate.Kernel()
	if err != nil {
		return err
	}
	return run(context.Background(), host.Categories)
}

func categoryDetails(id string) (out categories.Details, err error) {
	err = changeCategories(func(ctx context.Context, api categories.API) error {
		out, err = api.Category(ctx, id)
		return err
	})
	return out, err
}

// mergeCategories moves everything of a category to another one and deletes it. It also returns the
// name of the one that is gone then.
func mergeCategories(from string, into categories.MergeTarget) (merged categories.Merged, name string, err error) {
	err = changeCategories(func(ctx context.Context, api categories.API) error {
		gone, err := api.Category(ctx, from)
		if err != nil {
			return err
		}
		name = gone.Name
		merged, err = api.Merge(ctx, categories.Merge{FromID: from, Stamp: gone.Stamp, Into: into, NewID: kernel.NewID()})
		return err
	})
	return merged, name, err
}

func tryMergeCategories(from, into string) (out categories.Effects, err error) {
	err = changeCategories(func(ctx context.Context, api categories.API) error {
		out, err = api.TryMerge(ctx, categories.Merge{FromID: from, Into: categories.MergeTarget{ID: into}})
		return err
	})
	return out, err
}

// mergePreview says what a merge moves, by kind.
func mergePreview(e categories.Effects) string {
	var parts []string
	total := 0
	for _, part := range []struct {
		n   int
		key string
	}{
		{e.Transactions, "categories.mergePartTxns"}, {len(e.Budgets), "categories.mergePartBudgets"}, {e.Rules, "categories.mergePartRules"},
		{len(e.Children), "categories.mergePartChildren"}, {len(e.Others), "categories.mergePartOthers"},
	} {
		if part.n > 0 {
			parts = append(parts, uistate.T(part.key, part.n))
			total += part.n
		}
	}
	if total == 0 {
		return uistate.T("categories.mergePartNothing")
	}
	out := uistate.T("categories.mergePreview", total, e.Into) + " (" + strings.Join(parts, ", ") + ")"
	if len(e.Double) > 0 {
		out += " " + uistate.T("categories.mergeDouble", strings.Join(e.Double, ", "))
	}
	return out
}

func missingCategories() (out []categories.MissingRef, err error) {
	err = changeCategories(func(ctx context.Context, api categories.API) error {
		out, err = api.Missing(ctx)
		return err
	})
	return out, err
}

func repairMissingCategories() (out categories.Repaired, err error) {
	err = changeCategories(func(ctx context.Context, api categories.API) error {
		out, err = api.RepairMissing(ctx)
		return err
	})
	return out, err
}

func missingPlaceLabel(ref categories.MissingRef) string {
	place := uistate.T("categories.missingUse." + string(ref.Kind))
	if ref.Name != "" {
		return place + " (" + ref.Name + ")"
	}
	if ref.CategoryID != "" {
		return place + " (" + ref.CategoryID + ")"
	}
	return place
}
