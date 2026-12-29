// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package categories_test

import (
	"strings"
	"testing"
)

func TestNoMatchClampsLongQueryAndIsolatesBidi(t *testing.T) {
	f := examples()
	longQ := strings.Repeat("a", 200)
	s := open(t, f, "/categories?q="+longQ)
	s.WaitFor("clamped heading", func() bool {
		return strings.Contains(s.Text(), "No category is called")
	})
	if strings.Contains(s.Text(), strings.Repeat("a", 80)) {
		t.Fatalf("empty search heading echoes unclamped query: %s", s.Text())
	}
	if !strings.Contains(s.Text(), strings.Repeat("a", 60)+"…") {
		t.Fatalf("empty search heading missing clamped query: %s", s.Text())
	}
	if got := len(s.QueryAll("[data-nothing-found]")); got != 1 {
		t.Fatalf("found %d [data-nothing-found] wrappers, want 1", got)
	}

	sRTL := open(t, f, "/categories?q=عمل")
	sRTL.WaitFor("rtl heading", func() bool {
		return strings.Contains(sRTL.Text(), "No category is called")
	})
	if !strings.Contains(sRTL.Text(), "\u2068عمل\u2069") {
		t.Fatalf("empty search heading missing bidi isolation for RTL query: %q", sRTL.Text())
	}
}
