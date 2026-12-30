// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package categories_test

import (
	"testing"

	"github.com/monstercameron/CashFlux/internal/webui/language"
)

func TestSpanishCategoriesCopy(t *testing.T) {
	es, err := language.Read("es")
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]string{
		"web.categories.answer.sort":           "Clasificarlos",
		"web.categories.none.title":            "Ninguna categoría se llama «{q}»",
		"web.categories.one.allBack":           "Todo lo que se gastó en {name} en los últimos 12 meses volvió.",
		"web.categories.one.allGave":           "Todo lo que entró en {name} en los últimos 12 meses se devolvió.",
		"web.categories.one.own":               "{amount} en la propia {name}.",
		"web.categories.earlier.change":        "También cambian los meses anteriores de {budget}. {month}: {before} → {after}.",
		"web.categories.earlier.changeUnknown": "También cambian los meses anteriores de {budget}. {month} no se puede calcular sin tipo de cambio para {currencies}.",
	}
	for key, expected := range want {
		if got := es.Messages[key]; got != expected {
			t.Errorf("%s = %q, want %q", key, got, expected)
		}
	}
}
