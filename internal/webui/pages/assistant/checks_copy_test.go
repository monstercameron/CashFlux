// SPDX-License-Identifier: MIT

package assistant

import (
	"strings"
	"testing"
)

// Everything Insights can find has a switch, and the switch has a name.
func TestEveryCheckHasAName(t *testing.T) {
	kinds := map[string]bool{}
	for key := range factText {
		kinds[key] = true
	}
	for key := range factCounts {
		kinds[strings.TrimSuffix(key, ".several")] = true
	}
	for key := range kinds {
		if word, found := strings.CutPrefix(key, factCopy+"found."); found && Copy.Messages["web.assistant.check."+word] == "" {
			t.Errorf("the switch for %q has no name", word)
		}
	}
}
