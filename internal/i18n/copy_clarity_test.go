// SPDX-License-Identifier: MIT

package i18n

import (
	"regexp"
	"strings"
	"testing"
)

var (
	copyJargonRe = regexp.MustCompile(`\b(IndexedDB|WASM|UUID|PBKDF2|AES-GCM|payload|regex|stack trace|CRUD|gRPC|localhost)\b`)
	copyAbbrevRe = regexp.MustCompile(`\b(txns|accts|N/A)\b`)
)

// TestCopyClarityNoDevJargon guards the English catalog against technical
// developer jargon and shorthand abbreviations that leak into user-facing UI.
func TestCopyClarityNoDevJargon(t *testing.T) {
	var violations []string
	for k, v := range english {
		if m := copyJargonRe.FindString(v); m != "" {
			violations = append(violations, k+": contains dev jargon "+m)
		}
		if m := copyAbbrevRe.FindString(v); m != "" {
			violations = append(violations, k+": contains abbreviation "+m)
		}
	}
	if len(violations) > 0 {
		t.Fatalf("copy clarity violations (%d):\n  %s", len(violations), strings.Join(violations, "\n  "))
	}
}
