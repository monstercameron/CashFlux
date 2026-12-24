// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package main

import (
	"os"
	"strings"
	"testing"
)

func TestLandingPrivacyCopyMatchesBehavior(t *testing.T) {
	raw, err := os.ReadFile("main.go")
	if err != nil {
		t.Fatalf("read main.go: %v", err)
	}
	text := string(raw)
	for _, forbidden := range []string{
		"never phones home",
		"Your money stays on your device, encrypted.",
		`statPill("100%", "On your device")`,
		"No account required.",
	} {
		if strings.Contains(text, forbidden) {
			t.Errorf("landing page still makes outdated claim %q", forbidden)
		}
	}
	for _, want := range []string{
		"by default",
		"optional passcode encryption",
		"sync or an AI feature",
		"for local use",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("landing page is missing expected qualification %q", want)
		}
	}
}
