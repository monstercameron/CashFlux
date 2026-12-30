// SPDX-License-Identifier: MIT

package apphost

import (
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/categories"
)

func TestRenameCategoryUpdatesTileFilters(t *testing.T) {
	ctx := t.Context()
	w := newCatMergeWorld(t, catTestDay(2026, 12, 20))
	seedInto(w, kernel.Categories,
		spendCat("groc", "Groceries", ""),
		spendCat("dine", "Dining", ""),
	)
	spec := domain.WidgetSpec{
		ID: "w1", Title: "Groceries chart", Kind: domain.KindChart,
		Pipeline: &domain.Pipeline{Source: domain.Source{Kind: domain.SourceSeries, Series: domain.SeriesSpec{Filter: "cat:Groceries"}}},
	}
	seedInto(w, kernel.Placements, domain.Placement{ID: "pl1", Surface: "studio", Spec: spec})
	seedInto(w, kernel.CustomPages, domain.CustomPage{
		ID: "p1", Name: "Spending",
		Widgets: []domain.PageWidget{{ID: "pw1", Title: "Groceries widget", Spec: &spec}},
	})

	form, err := w.h.Categories.Form(ctx, "groc", "")
	if err != nil {
		t.Fatal(err)
	}
	form.Draft.Name = "Supermarket"
	rc, err := w.h.Categories.Edit(ctx, form.Draft)
	if err != nil {
		t.Fatal(err)
	}

	got, err := kernel.Query(ctx, w.h.Kernel, func(r kernel.Reader) ([2]string, error) {
		var out [2]string
		pl, ok, err := kernel.Get(r, kernel.Placements, "studio/pl1")
		if err != nil || !ok {
			return out, err
		}
		pg, ok, err := kernel.Get(r, kernel.CustomPages, "p1")
		if err != nil || !ok {
			return out, err
		}
		out[0] = pl.Spec.Pipeline.Source.Series.Filter
		out[1] = pg.Widgets[0].Spec.Pipeline.Source.Series.Filter
		return out, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if got[0] != "cat:groc" || got[1] != "cat:groc" {
		t.Fatalf("after rename: placement=%q widget=%q, want both %q", got[0], got[1], "cat:groc")
	}

	// Undo restores the original cat:Groceries filters; Redo pins them again.
	undo, err := w.h.Kernel.Undo(ctx, rc)
	if err != nil {
		t.Fatalf("Undo: %v", err)
	}
	gotUndo, err := kernel.Query(ctx, w.h.Kernel, func(r kernel.Reader) ([2]string, error) {
		var out [2]string
		pl, _, err := kernel.Get(r, kernel.Placements, "studio/pl1")
		if err != nil {
			return out, err
		}
		pg, _, err := kernel.Get(r, kernel.CustomPages, "p1")
		if err != nil {
			return out, err
		}
		out[0] = pl.Spec.Pipeline.Source.Series.Filter
		out[1] = pg.Widgets[0].Spec.Pipeline.Source.Series.Filter
		return out, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if gotUndo[0] != "cat:Groceries" || gotUndo[1] != "cat:Groceries" {
		t.Fatalf("after undo: placement=%q widget=%q, want both %q", gotUndo[0], gotUndo[1], "cat:Groceries")
	}
	if _, err := w.h.Kernel.Undo(ctx, undo); err != nil {
		t.Fatalf("Redo: %v", err)
	}

	// Subsequent merge must update both pinned filters to cat:dine.
	details, err := w.h.Categories.Category(ctx, "groc")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.h.Categories.Merge(ctx, categories.Merge{FromID: "groc", Stamp: details.Stamp, Into: categories.MergeTarget{ID: "dine"}}); err != nil {
		t.Fatal(err)
	}
	gotMerged, err := kernel.Query(ctx, w.h.Kernel, func(r kernel.Reader) ([2]string, error) {
		var out [2]string
		pl, _, err := kernel.Get(r, kernel.Placements, "studio/pl1")
		if err != nil {
			return out, err
		}
		pg, _, err := kernel.Get(r, kernel.CustomPages, "p1")
		if err != nil {
			return out, err
		}
		out[0] = pl.Spec.Pipeline.Source.Series.Filter
		out[1] = pg.Widgets[0].Spec.Pipeline.Source.Series.Filter
		return out, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if gotMerged[0] != "cat:dine" || gotMerged[1] != "cat:dine" {
		t.Fatalf("after merge: placement=%q widget=%q, want both %q", gotMerged[0], gotMerged[1], "cat:dine")
	}
}
