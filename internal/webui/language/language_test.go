// SPDX-License-Identifier: MIT

//go:build !js || !wasm || preview

package language

import (
	"os"
	"regexp"
	"slices"
	"testing"
)

func TestWasmTagsMatchTextsDir(t *testing.T) {
	// Keep the release WASM tag list identical to the embedded texts/*.json files.
	src, err := os.ReadFile("language_wasm.go")
	if err != nil {
		t.Fatal(err)
	}
	want := Tags()
	for _, tag := range want {
		if !containsQuoted(string(src), tag) {
			t.Errorf("language_wasm.go does not list %q (texts dir has %v)", tag, want)
		}
	}
	if !slices.Contains(want, "es") {
		t.Errorf("expected es in %v", want)
	}
}

func containsQuoted(s, tag string) bool {
	q := `"` + tag + `"`
	for i := 0; i+len(q) <= len(s); i++ {
		if s[i:i+len(q)] == q {
			return true
		}
	}
	return false
}

func TestParseTextsMergesAndRejectsBadJSON(t *testing.T) {
	out := newTexts()
	if err := parseTexts("a.pages.json", []byte(`{"messages":{"k":"v"}}`), &out); err != nil {
		t.Fatal(err)
	}
	if err := parseTexts("a.kernel.json", []byte(`{"kernel":{"e":"m"}}`), &out); err != nil {
		t.Fatal(err)
	}
	if out.Messages["k"] != "v" || out.Kernel["e"] != "m" {
		t.Fatalf("unexpected merged texts: %+v", out)
	}
	if err := parseTexts("bad.json", []byte(`{`), &out); err == nil {
		t.Error("accepted invalid JSON")
	}
}

// TestSpanishTextsAvoidForbiddenWords pins R7-5-2: Spanish copy must use CashFlux's chosen terms
// ("movimientos" instead of "transacciones", "recuadros" instead of "cuadros").
func TestSpanishTextsAvoidForbiddenWords(t *testing.T) {
	texts, err := Read("es")
	if err != nil {
		t.Fatalf("Read(es): %v", err)
	}
	forbidden := []*regexp.Regexp{
		regexp.MustCompile(`(?i)\btransacci(?:ón|on|ones)\b`),
		regexp.MustCompile(`(?i)\bcuadros?\b`),
	}
	check := func(kind string, entries map[string]string) {
		for key, val := range entries {
			for _, re := range forbidden {
				if hit := re.FindString(val); hit != "" {
					t.Errorf("es %s %q uses forbidden word %q: %q", kind, key, hit, val)
				}
			}
		}
	}
	check("messages", texts.Messages)
	check("kernel", texts.Kernel)
	for key, forms := range texts.Plurals {
		check("plurals."+key, forms)
	}
}
