// SPDX-License-Identifier: MIT

//go:build !js || !wasm || preview

package language_test

import (
	"testing"

	"github.com/monstercameron/CashFlux/internal/webui/language"
)

// "Open" is a command on a button and a state of a step, and "off" and "paid" take the gender of what they
// are said of. Spanish has another word for each.
func TestAStateIsSaidAsAState(t *testing.T) {
	es, err := language.Read("es")
	if err != nil {
		t.Fatal(err)
	}
	for key, want := range map[string]string{
		"web.picture.stop.open":          "Pendiente",
		"web.settings.sync.short.off":    "Desactivada",
		"web.settings.sync.short.sample": "Desactivada",
		"web.household.paid":             "Marcar como pagado",
	} {
		if got := es.Messages[key]; got != want {
			t.Errorf("%s is %q, want %q", key, got, want)
		}
	}
}
