// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package design_test

import (
	"context"
	"regexp"
	"strings"
	"testing"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/kit"

	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// The line under a long title ran into its last words: the button took the room of its margin away from it.
func TestATitleOfSeveralLinesKeepsItsHeight(t *testing.T) {
	rules := rulesOf(t, func(ctx context.Context) h.Node {
		return design.Rows(ctx, design.RowsOpts{Label: kit.Lit("Accounts"), OnFold: func(string, bool) {},
			Groups: rx.Const([]design.Group{{ID: "abroad", Title: "Everything abroad that we should consolidate", Note: "€5 and £3"}})})
	})
	got := rules(`<button[^>]*aria-expanded[^>]*>`, "")
	for _, want := range []string{"margin:calc(-1*var(--fw-space-2xs))0", "padding:var(--fw-space-2xs)0", "box-sizing:border-box"} {
		if !strings.Contains(got, want) {
			t.Errorf("%q is missing from %q", want, got)
		}
	}
}

// The sum of a group that folds stood 3 px below its title, on the foot of the chevron.
func TestTheSumOfAGroupStandsOnTheLineOfItsTitle(t *testing.T) {
	rules := rulesOf(t, func(ctx context.Context) h.Node {
		return design.Rows(ctx, design.RowsOpts{Label: kit.Lit("Accounts"), OnFold: func(string, bool) {},
			Groups: rx.Const([]design.Group{{ID: "cash", Title: "Cash and savings", Rows: []design.Row{{ID: "a", Title: "Checking"}}}})})
	})
	if got := rules(regexp.QuoteMeta("</svg></span>")+`<span[^>]*>`, ""); !strings.Contains(got, "align-self:baseline") {
		t.Errorf("the words of the title have only these rules: %q", got)
	}
}

// The name of a group in one long word made the page twice as wide as a phone of 320 px: the button and the words
// in it did not get narrower than the longest word, so that nothing divided it.
func TestALongWordInTheTitleOfAGroupDoesNotWidenThePage(t *testing.T) {
	rules := rulesOf(t, func(ctx context.Context) h.Node {
		return design.Rows(ctx, design.RowsOpts{Label: kit.Lit("Accounts"), OnFold: func(string, bool) {},
			Groups: rx.Const([]design.Group{{ID: "power", Title: "Donaudampfschifffahrtselektrizitätenhauptbetriebswerk", Rows: []design.Row{{ID: "a", Title: "Checking"}}}})})
	})
	for part, want := range map[string]string{
		`<button[^>]*aria-expanded[^>]*>`:                         "max-inline-size:100%",
		`<span[^>]*><span[^>]*aria-hidden[^>]*><svg`:              "min-width:0",
		regexp.QuoteMeta("</svg></span>") + `<span[^>]*id=[^>]*>`: "min-width:0",
	} {
		if got := rules(part, ""); !strings.Contains(got, want) {
			t.Errorf("%q is missing from the rules of %s: %q", want, part, got)
		}
	}
}
