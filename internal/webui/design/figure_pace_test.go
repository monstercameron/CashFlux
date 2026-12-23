// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package design_test

import (
	"context"
	"strings"
	"testing"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// More than usual is no error: nothing about it is red, and it does not read like a budget.
func TestBarsAgainstTheUsualAmount(t *testing.T) {
	bar := design.PaceBar{ID: "out", Name: "Eating out", Says: "$120.40 more than usual", Spent: money.New(29220, "USD"), Limit: money.New(17180, "USD"), Compare: true}
	s := showpiece(t, design.ShowpieceOpts{Picture: design.PacePicture(rx.Const([]design.PaceBar{bar}))})
	if text := s.Text(); !strings.Contains(text, "$292.20, usually $171.80") || strings.Contains(text, "of $171.80") {
		t.Errorf("it reads %q", text)
	}
	if red, ink := len(s.QueryAll(`[data-over="true"]`)), len(s.QueryAll(`[data-over="usual"]`)); red != 0 || ink != 1 {
		t.Errorf("%d bars are red and %d are ink", red, ink)
	}
}

// The limits of all bars stand under each other, however long the words behind a bar are: every bar shares
// the columns of the picture.
func TestAllBarsShareTheirColumns(t *testing.T) {
	bars := []design.PaceBar{
		{ID: "shopping", Name: "Shopping", Says: "$2,314.50 more than usual", Spent: money.New(256500, "USD"), Limit: money.New(25050, "USD"), Elapsed: 71},
		{ID: "travel", Name: "Travel", Says: "$210 less", Limit: money.New(21000, "USD"), Elapsed: 71},
	}
	rules := rulesOf(t, func(ctx context.Context) h.Node {
		return design.Showpiece(ctx, design.ShowpieceOpts{ID: "bars", Picture: design.PacePicture(rx.Const(bars))})
	})
	for what, element := range map[string]string{"the list": `<ol[^>]*role="list"[^>]*>`, "a bar": `<li[^>]*data-bar="travel"[^>]*>`, "its row": `<div[^>]*data-whole="false"[^>]*>`} {
		if got := rules(element, "@container (min-width: 44rem)"); !strings.Contains(got, "grid-template-columns:subgrid") {
			t.Errorf("%s has columns of its own: %q", what, got)
		}
	}
}
