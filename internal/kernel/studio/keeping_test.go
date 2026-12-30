// SPDX-License-Identifier: MIT

package studio_test

import (
	"errors"
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/kernel/studio"
)

func (h *home) done(t *testing.T) func(kernel.Receipt, error) kernel.Receipt {
	return func(r kernel.Receipt, err error) kernel.Receipt {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
		return r
	}
}

func (h *home) breaks(t *testing.T, entry string) string {
	t.Helper()
	_, err := h.Reverse(t.Context(), entry, func(*kernel.Tx, kernel.Reversal) error { return nil })
	var invalid *kernel.InvalidError
	if errors.As(err, &invalid) {
		return invalid.Problems[0].Code
	}
	if err != nil {
		t.Fatal(err)
	}
	return ""
}

func (h *home) formula(t *testing.T, name, formula string) kernel.Receipt {
	t.Helper()
	d := h.figure(t, name)
	return h.done(t)(h.EditFigure(t.Context(), studio.FigureEdit{
		FigureDraft: studio.FigureDraft{Name: name, Title: d.Title.Text, Formula: formula, Shown: d.Shown, About: d.About.Text}, Stamp: d.Stamp}))
}

func TestAnUndoLeavesNoFigureThatCannotBeWorkedOut(t *testing.T) {
	add := func(t *testing.T, h *home, name, formula string) kernel.Receipt {
		t.Helper()
		return h.done(t)(h.AddFigure(t.Context(), studio.FigureDraft{Name: name, Title: name, Formula: formula}))
	}
	for _, test := range []struct {
		name          string
		change, later func(t *testing.T, h *home) kernel.Receipt
		code          string
	}{
		{"a later one uses it", func(t *testing.T, h *home) kernel.Receipt { return add(t, h, "base", "income / 2") },
			func(t *testing.T, h *home) kernel.Receipt { return add(t, h, "above", "base * 3") }, studio.RuleUsed},
		{"two would use each other", func(t *testing.T, h *home) kernel.Receipt {
			add(t, h, "one", "income")
			add(t, h, "two", "one * 2")
			h.formula(t, "two", "income")
			h.formula(t, "one", "two * 2")
			return h.formula(t, "one", "income")
		}, func(t *testing.T, h *home) kernel.Receipt { return h.formula(t, "two", "one * 2") }, studio.RuleFigure},
		{"what it uses is gone", func(t *testing.T, h *home) kernel.Receipt {
			add(t, h, "base", "income / 2")
			add(t, h, "above", "base * 3")
			return h.done(t)(h.RemoveFigure(t.Context(), "above"))
		}, func(t *testing.T, h *home) kernel.Receipt { return h.done(t)(h.RemoveFigure(t.Context(), "base")) }, studio.RuleFigure},
		{"another one was added", func(t *testing.T, h *home) kernel.Receipt { return add(t, h, "base", "income / 2") },
			func(t *testing.T, h *home) kernel.Receipt { return add(t, h, "other", "income * 3") }, ""},
	} {
		t.Run(test.name, func(t *testing.T) {
			h := household(t)
			change := test.change(t, h)
			back := h.done(t)(h.Undo(t.Context(), change))
			h.done(t)(h.Undo(t.Context(), back))
			later := test.later(t, h)
			if got := h.breaks(t, change.EntryID); got != test.code {
				t.Fatalf("refused for %q, want %q", got, test.code)
			}
			if test.code == "" {
				return
			}
			h.done(t)(h.Undo(t.Context(), later))
			if got := h.breaks(t, change.EntryID); got != "" {
				t.Errorf("nothing stands in the way any more, and still %q", got)
			}
		})
	}
}

// A figure that is damaged already can still be brought back to how it was damaged before.
func TestAnUndoLeavesADamagedFigureAsItWas(t *testing.T) {
	h := household(t)
	kerneltest.Seed(t, h.Fixture, kernel.Molecules, domain.Molecule{Name: "bad", Title: "Bad", Formula: "nowhere * 2"})
	rename := func(title string) kernel.Receipt {
		return h.done(t)(h.Do(t.Context(), kernel.Command{Name: "test.rename", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
			return kernel.Put(tx, kernel.Molecules, domain.Molecule{Name: "bad", Title: title, Formula: "nowhere * 2"})
		}}))
	}
	first := rename("Worse")
	h.done(t)(h.AddFigure(t.Context(), studio.FigureDraft{Name: "other", Title: "Other", Formula: "income"}))
	if got := h.breaks(t, first.EntryID); got != "" {
		t.Errorf("refused for %q, although it was damaged before", got)
	}
}

// A figure of an earlier version names one that there is not. Adding that one and undoing it leaves the old one as it
// was, whatever else came since, but not a figure that uses it since.
func TestAnUndoLeavesAnOldUseWithoutAFigureAsItWas(t *testing.T) {
	h := household(t)
	kerneltest.Seed(t, h.Fixture, kernel.Molecules, domain.Molecule{Name: "bad", Title: "Bad", Formula: "base * 2"})
	add := func(name, formula string) kernel.Receipt {
		return h.done(t)(h.AddFigure(t.Context(), studio.FigureDraft{Name: name, Title: name, Formula: formula}))
	}
	base := add("base", "income / 2")
	add("other", "income")
	later := add("above", "base * 3")
	if got := h.breaks(t, base.EntryID); got != studio.RuleUsed {
		t.Errorf("a figure that came since would lose it: got %q", got)
	}
	h.done(t)(h.Undo(t.Context(), later))
	if got := h.breaks(t, base.EntryID); got != "" {
		t.Errorf("refused for %q, although the old figure had none before", got)
	}
}
