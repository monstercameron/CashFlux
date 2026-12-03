// SPDX-License-Identifier: MIT

package tokens

import (
	"strings"
	"testing"
)

func TestRootEntriesAreUniqueAndValid(t *testing.T) {
	entries := RootEntries()
	if len(entries) == 0 {
		t.Fatal("RootEntries returned empty slice")
	}
	seen := make(map[string]bool, len(entries))
	for _, e := range entries {
		if !strings.HasPrefix(e.Name, "--") {
			t.Errorf("token name %q must start with --", e.Name)
		}
		if strings.TrimSpace(e.Value) == "" {
			t.Errorf("token %q has empty value", e.Name)
		}
		if seen[e.Name] {
			t.Errorf("duplicate :root token %q", e.Name)
		}
		seen[e.Name] = true
	}
}
