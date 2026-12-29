// SPDX-License-Identifier: MIT

package apphost

import (
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/budgets"
	"github.com/monstercameron/CashFlux/internal/kernel/categories"
)

// Moving or merging loan-payment categories in the sample household must warn about the exact
// finished-month changes that Budgets shows afterwards.
func TestSampleHouseholdEarlierWarnings(t *testing.T) {
	w := newCatMergeWorld(t, catTestDay(2026, 11, 20))
	if _, err := w.h.Settings.StartSample(t.Context()); err != nil {
		t.Fatal(err)
	}
	cats := readAll(w, kernel.Categories)
	catID := func(name string) string {
		for _, c := range cats {
			if c.Name == name {
				return c.ID
			}
		}
		t.Fatalf("category %q not found", name)
		return ""
	}
	buds := readAll(w, kernel.Budgets)
	names := make(map[string]string, len(buds))
	for _, b := range buds {
		names[b.ID] = b.Name
	}
	months := []time.Time{catTestDay(2021, 11, 1), catTestDay(2025, 5, 1), catTestDay(2026, 10, 1)}
	snap := func() map[string]string {
		out := map[string]string{}
		for _, m := range months {
			pg, err := w.h.Budgets.Page(t.Context(), budgets.View{From: m, To: m.AddDate(0, 1, -1)})
			if err != nil {
				t.Fatal(err)
			}
			for _, l := range pg.Budgets {
				out[l.ID+"|"+m.Format("2006-01")] = l.Gone().String()
			}
		}
		return out
	}
	before := snap()
	check := func(label string, said []categories.EarlierBudget, do func() (kernel.Receipt, error)) {
		r, err := do()
		if err != nil {
			t.Fatal(label, err)
		}
		defer func() {
			if _, err := w.h.Kernel.Undo(t.Context(), r); err != nil {
				t.Fatal(label, err)
			}
		}()
		after := snap()
		got := map[string]categories.EarlierBudget{}
		for _, e := range said {
			got[e.Name] = e
		}
		for id, name := range names {
			var latest string
			var latestM time.Time
			for _, m := range months {
				k := id + "|" + m.Format("2006-01")
				if before[k] != after[k] {
					latest = m.Format("2006-01") + " " + before[k] + " -> " + after[k]
					latestM = m
				}
			}
			if latest == "" {
				continue
			}
			e, ok := got[name]
			if !ok {
				t.Fatalf("%s: %s changed (%s), but no earlier-month warning was returned", label, name, latest)
			}
			want := before[id+"|"+latestM.Format("2006-01")] + " -> " + after[id+"|"+latestM.Format("2006-01")]
			if e.Month.Equal(latestM) && e.Before.String()+" -> "+e.After.String() != want {
				t.Errorf("%s: %s %s happened %q, warned %q", label, name, latestM.Format("2006-01"), want, e.Before.String()+" -> "+e.After.String())
			}
		}
	}

	autoID := catID("Auto loans")
	f, err := w.h.Categories.Form(t.Context(), autoID, "")
	if err != nil {
		t.Fatal(err)
	}
	f.Draft.PartOfID = ""
	eff, err := w.h.Categories.TryEdit(t.Context(), f.Draft)
	if err != nil {
		t.Fatal(err)
	}
	check("move Auto loans", eff.Earlier, func() (kernel.Receipt, error) { return w.h.Categories.Edit(t.Context(), f.Draft) })

	mortID := catID("Mortgage")
	d, err := w.h.Categories.Category(t.Context(), mortID)
	if err != nil {
		t.Fatal(err)
	}
	ask := categories.Merge{FromID: mortID, Stamp: d.Stamp, Into: categories.MergeTarget{ID: autoID}, NewID: "x"}
	meff, err := w.h.Categories.TryMerge(t.Context(), ask)
	if err != nil {
		t.Fatal(err)
	}
	check("merge Mortgage -> Auto loans", meff.Earlier, func() (kernel.Receipt, error) {
		m, err := w.h.Categories.Merge(t.Context(), ask)
		return m.Receipt, err
	})
}
