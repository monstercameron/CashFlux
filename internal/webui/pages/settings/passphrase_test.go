// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package settings_test

import (
	"testing"

	"github.com/monstercameron/GoWebFrameWerks/web/device"

	"github.com/monstercameron/CashFlux/internal/webui/webuitest"
)

// Every field for the passphrase of a backup hides what is typed, and the browser does not offer it again.
func TestPassphraseIsHidden(t *testing.T) {
	hidden := func(s *webuitest.Screen, label string) {
		t.Helper()
		field := s.Field(label)
		kind, _ := field.Attr("type")
		offers, _ := field.Attr("autocomplete")
		if kind != "password" || offers != "off" {
			t.Errorf("%s: type=%q, autocomplete=%q", label, kind, offers)
		}
	}
	s, _ := open(t, "/settings?view=data&open=backup")
	hidden(s, "Passphrase")
	hidden(s, "Type it again")

	s, _ = open(t, "/settings?view=data&open=restore")
	s.WaitFor("the place for a file", func() bool { return len(s.QueryAll(`input[type="file"]`)) > 0 })
	s.QueryAll(`input[type="file"]`)[0].SelectFiles(device.NewMemoryFile("locked.cfbak", "application/octet-stream", []byte("x")))
	s.WaitFor("the question", has(s, "Enter the passphrase it was saved with."))
	hidden(s, "Passphrase")
}
