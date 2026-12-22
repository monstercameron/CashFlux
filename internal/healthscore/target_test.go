// SPDX-License-Identifier: MIT

package healthscore

import (
	"fmt"
	"math"
	"os"
	"strings"
	"testing"
)

// The amounts come from the Lean model.
func TestWhatIsMissingMatchesTheProvedModel(t *testing.T) {
	raw, err := os.ReadFile("../../formal/lean/vectors/health-targets.tsv")
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(string(raw)), "\n")
	if len(lines) < 1000 {
		t.Fatalf("%d lines", len(lines))
	}
	for _, line := range lines {
		var amount, percent, whole, more, less int64
		if _, err := fmt.Sscan(line, &amount, &percent, &whole, &more, &less); err != nil {
			t.Fatal(err)
		}
		reach, err := toReach(amount, percent, whole)
		if err != nil || reach != more {
			t.Fatalf("%s: %d to reach, %v", line, reach, err)
		}
		stay, err := toStay(amount, percent, whole)
		if err != nil || stay != less {
			t.Fatalf("%s: %d to stay, %v", line, stay, err)
		}
	}
	if _, err := toReach(0, 105, math.MaxInt64); err == nil {
		t.Error("more than there can be")
	}
	if _, err := toStay(0, 105, math.MaxInt64); err == nil {
		t.Error("more than there can be")
	}
}
