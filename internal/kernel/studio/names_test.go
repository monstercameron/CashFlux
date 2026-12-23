// SPDX-License-Identifier: MIT

package studio_test

import (
	"errors"
	"os"
	"reflect"
	"regexp"
	"testing"

	"github.com/monstercameron/CashFlux/internal/i18n"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/studio"
)

// An earlier version kept what people made by its name, so saving a second one replaced the first, and
// deleting went by the name that was typed (#635).
func TestTilesWithOneNameStayApart(t *testing.T) {
	h := household(t)
	first, second := on(figure("income"), "home"), on(figure("expense"), "trip")
	first.ID, second.ID = "us:first", "us:second"
	first.Title, second.Title = "Money", "Money"
	h.add(t, first)
	h.add(t, second)
	shows := func(when, id, want string) {
		t.Helper()
		shown, err := h.Tile(t.Context(), id, studio.View{})
		if err != nil {
			t.Fatalf("%s: %v", when, err)
		}
		if text(shown) != want {
			t.Errorf("%s: %s shows %s, want %s", when, id, text(shown), want)
		}
	}
	shows("after adding", "us:first", "3000.00")
	shows("after adding", "us:second", "1125.00; without CHF")
	if err := h.edit(t, "us:second", func(e *studio.Edit) { e.Lines[0].Formula = "income - income" }); err != nil {
		t.Fatal(err)
	}
	shows("after a change of the other", "us:first", "3000.00")
	if _, err := h.RemoveTile(t.Context(), "us:second"); err != nil {
		t.Fatal(err)
	}
	shows("after the other was deleted", "us:first", "3000.00")
	if at := h.places(t, "us:first"); at != "home" {
		t.Errorf("it stands on %s", at)
	}
}

// Deleting a formula said nothing when it failed (#635).
func TestAChangeThatCannotBeSavedSaysSo(t *testing.T) {
	h := household(t)
	h.add(t, on(figure("income"), "home"))
	full := errors.New("disk full")
	h.Store.FailCommits(full)
	before := h.Store.Dump()
	for name, do := range map[string]func() (kernel.Receipt, error){
		"delete a figure": func() (kernel.Receipt, error) { return h.RemoveFigure(t.Context(), "kept") },
		"delete a tile":   func() (kernel.Receipt, error) { return h.RemoveTile(t.Context(), "us:t") },
		"add a figure": func() (kernel.Receipt, error) {
			return h.AddFigure(t.Context(), studio.FigureDraft{Title: "Half", Formula: "income / 2"})
		},
	} {
		if receipt, err := do(); !errors.Is(err, full) || receipt.Changed() {
			t.Errorf("%s: got %+v and %v", name, receipt, err)
		}
	}
	if !reflect.DeepEqual(before, h.Store.Dump()) {
		t.Error("something changed")
	}
}

// Problems were shown as raw messages of the program (#635).
func TestEveryProblemHasWording(t *testing.T) {
	for _, file := range []string{"api.go", "../workflows/api.go", "../settings/look.go", "../pages/api.go"} {
		source, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		codes := regexp.MustCompile(`= "(\w+\.problem\.\w+)"`).FindAllSubmatch(source, -1)
		if len(codes) < 5 {
			t.Errorf("%s: only %d problems found", file, len(codes))
		}
		for _, code := range codes {
			if key := string(code[1]); i18n.Source(key) == key {
				t.Errorf("%s has no wording", key)
			}
		}
	}
}
