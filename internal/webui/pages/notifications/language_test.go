// SPDX-License-Identifier: MIT

package notifications

import (
	"reflect"
	"testing"

	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// The app keeps the days in its messages in English.
func TestDaysInAMessageAreInTheLanguageOfThePage(t *testing.T) {
	kept := []any{"Rent", "Mar 12, 2026", "January 2026", int64(3)}
	if got := inLanguage(kept); !reflect.DeepEqual(got, kept) {
		t.Errorf("in English %v", got)
	}
	design.SetLanguage("es")
	t.Cleanup(func() { design.SetLanguage("en") })
	if got, want := inLanguage(kept), []any{"Rent", "12 mar 2026", "enero de 2026", int64(3)}; !reflect.DeepEqual(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
}
