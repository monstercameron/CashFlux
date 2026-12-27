// SPDX-License-Identifier: MIT

package assistant

import (
	"testing"
)

func TestUnderstandRound5Fixes(t *testing.T) {
	k := wednesday
	declined := []string{
		"How much am I owed?",
		"How much money is owed to us?",
		"¿Gastamos más que el mes pasado?",
		"¿Cuánto más gastamos este mes?",
	}
	for _, q := range declined {
		if got := understand(q, k); got.topic != noTopic {
			t.Errorf("understand(%q) = %+v, want declined (noTopic)", q, got)
		}
	}
	// Repeated/ongoing costs ask instead of answering Yes for a single payment (R6-S3-M2).
	asksClarify := []string{
		"Can I afford $50 biweekly?",
		"Can I afford a $200 lease?",
		"Can I afford a $15 subscription?",
		"Can I afford a $100 membership?",
		"¿Puedo pagar $20 mensuales?",
		"¿Puedo pagar $30 a plazos?",
	}
	for _, q := range asksClarify {
		if got := understand(q, k); got.topic != onAffordAsk {
			t.Errorf("understand(%q) = %+v, want onAffordAsk", q, got)
		}
	}
	// A clear count times a price is worked out (R6-S3-M2).
	for _, q := range []string{"Can I afford two $50 jackets?", "¿Puedo comprar dos chaquetas de $50?"} {
		if got := understand(q, k); got.topic != onAfford || got.price.Amount != 100_00 {
			t.Errorf("understand(%q) = %+v, want onAfford $100", q, got)
		}
	}

	// Still understood.
	if got := understand("¿En qué gastamos más este mes?", k); got.topic != onMost {
		t.Errorf("understand(Spanish en qué most) = %+v, want onMost", got)
	}
	if got := understand("How much do I owe?", k); got.topic != onDebt {
		t.Errorf("understand(How much do I owe?) = %+v, want onDebt", got)
	}
	// "menos" is no longer stripped as filler.
	if fillers["menos"] {
		t.Error("expected menos not to be in fillers")
	}
}

func TestSayDebtUsesFigureDebt(t *testing.T) {
	h := household(t)
	h.put(t, "c", "q", "How much do I owe?")
	expl, err := h.Explain(t.Context(), "q-a")
	if err != nil {
		t.Fatal(err)
	}
	if len(expl.Figures) == 0 || expl.Figures[0].Says.Kind != FigureDebt {
		t.Fatalf("sayDebt figures = %+v, want FigureDebt", expl.Figures)
	}
}
