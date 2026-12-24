// SPDX-License-Identifier: MIT

package language

import (
	"strings"
	"testing"
)

func TestSpanishPrivacyCopyMatchesEnglish(t *testing.T) {
	texts, err := Read("es")
	if err != nil {
		t.Fatalf("read Spanish texts: %v", err)
	}
	for key, forbidden := range map[string][]string{
		"web.help.where.a":               {"ningún otro sitio", "todavía no los guarda"},
		"web.help.assistant.a":           {"no se envía nada a nadie", "Todavía no puedes conectar un servicio de IA"},
		"web.settings.answer.local":      {"solo están en este dispositivo"},
		"web.settings.answer.local.none": {"solo están en este dispositivo"},
	} {
		got := texts.Messages[key]
		if got == "" {
			t.Errorf("missing Spanish message %q", key)
			continue
		}
		lower := strings.ToLower(got)
		for _, bad := range forbidden {
			if strings.Contains(lower, strings.ToLower(bad)) {
				t.Errorf("Spanish %q still contains outdated claim %q: %q", key, bad, got)
			}
		}
	}
	for key, want := range map[string][]string{
		"web.about.ai.usage":             {"tipos de cambio", "códigos"},
		"web.help.where.a":               {"sincronización", "IA"},
		"web.help.assistant.a":           {"IA", "ayudantes"},
		"web.settings.answer.local":      {"sincronización", "IA"},
		"web.settings.answer.local.none": {"sincronización", "IA"},
	} {
		got := texts.Messages[key]
		for _, term := range want {
			if !strings.Contains(got, term) {
				t.Errorf("Spanish %q should mention %q: %q", key, term, got)
			}
		}
	}
}
