// SPDX-License-Identifier: MIT

//go:build !js || !wasm || preview

package language

import "testing"

func TestSpanishTransactionsGenderAndTerms(t *testing.T) {
	got, err := Read("es")
	if err != nil {
		t.Fatalf("Read(es): %v", err)
	}
	for key, want := range map[string]string{
		"web.transactions.d.itself.show":      "Clasificada automáticamente por CashFlux (sin confirmar)",
		"web.transactions.d.rule.show":        "La eligió una regla",
		"web.transactions.file.filed.flagged": "Está en {category}, y está marcado para revisar.",
		"web.transactions.sum.moved":          "{amount} movidos",
		"web.transactions.did.addRefund":      "Movimiento añadido. Vincúlalo con la compra original.",
	} {
		if got.Messages[key] != want {
			t.Errorf("%s = %q, want %q", key, got.Messages[key], want)
		}
	}
	if other := got.Plurals["web.transactions.review.all"]["other"]; other != "Usar las {count}" {
		t.Errorf("web.transactions.review.all.other = %q, want %q", other, "Usar las {count}")
	}
	if val := got.Kernel["transactions.problem.linkTaken"]; val != "Esto ya está vinculado con otra cosa. Desvincúlalo antes." {
		t.Errorf("transactions.problem.linkTaken = %q", val)
	}
}
