// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package design_test

import (
	"strings"
	"testing"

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
