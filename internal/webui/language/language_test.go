// SPDX-License-Identifier: MIT

//go:build !js || !wasm || preview

package language

import (
	"os"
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
