// SPDX-License-Identifier: MIT

package studio_test

import (
	"errors"
	"testing"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/studio"
)

func TestEmptyFigureFormulaReturnsRequiredProblem(t *testing.T) {
	h := household(t)
	_, err := h.AddFigure(t.Context(), studio.FigureDraft{Title: "Blank", Formula: "   "})
	var inv *kernel.InvalidError
	if !errors.As(err, &inv) || len(inv.Problems) == 0 {
		t.Fatalf("got err = %v, want InvalidError", err)
	}
	if inv.Problems[0].Field != "formula" || inv.Problems[0].Code != studio.ProblemText {
		t.Fatalf("got problem %+v, want formula/%s", inv.Problems[0], studio.ProblemText)
	}
}
