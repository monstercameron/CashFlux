// SPDX-License-Identifier: MIT

package i18n

import (
	"bytes"
	"maps"
	"testing"
)

// TestImportJSONDamagedLeavesBundleUnchanged cuts and mutates an exported
// language bundle at many offsets and verifies every failed import leaves all
// existing translations unchanged.
func TestImportJSONDamagedLeavesBundleUnchanged(t *testing.T) {
	b := DefaultBundle()
	if err := b.ImportJSON([]byte(`{"es":{"nav.home":"Inicio","nav.bills":"Facturas","settings.title":"Ajustes"}}`)); err != nil {
		t.Fatal(err)
	}
	before := make(map[Lang]Catalog, len(b.Langs))
	for lang, cat := range b.Langs {
		before[lang] = maps.Clone(cat)
	}
	assertSame := func(t *testing.T, label string) {
		t.Helper()
		if len(b.Langs) != len(before) {
			t.Fatalf("%s changed language count: got %d, want %d", label, len(b.Langs), len(before))
		}
		for lang, want := range before {
			if !maps.Equal(b.Langs[lang], want) {
				t.Fatalf("%s changed catalog for %q", label, lang)
			}
		}
	}

	raw := []byte(`{"fr":{"nav.home":"Accueil","nav.bills":"Factures","settings.title":"Parametres"}}`)
	for cut := range len(raw) {
		if err := b.ImportJSON(raw[:cut]); err == nil {
			t.Errorf("ImportJSON accepted cut at %d/%d", cut, len(raw))
		}
		assertSame(t, "cut")
	}
	inStr, escaped := false, false
	for i, ch := range raw {
		isStructural := false
		switch {
		case escaped:
			escaped = false
		case ch == '\\' && inStr:
			escaped = true
		case ch == '"':
			inStr = !inStr
		case !inStr && (ch == '{' || ch == '}' || ch == ':' || ch == ','):
			isStructural = true
		}
		damaged := bytes.Clone(raw)
		damaged[i] ^= 0xFF
		err := b.ImportJSON(damaged)
		if isStructural && err == nil {
			t.Errorf("ImportJSON accepted structural flip at %d (%q)", i, ch)
		}
		if err != nil {
			assertSame(t, "flip")
			continue
		}
		// Reset after a valid string-content mutation so the next case starts clean.
		b.Langs = make(map[Lang]Catalog, len(before))
		for lang, want := range before {
			b.Langs[lang] = maps.Clone(want)
		}
	}
}
