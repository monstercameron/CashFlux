// SPDX-License-Identifier: MIT

package txntoolbar

import (
	"fmt"
	"strings"
	"testing"
)

func TestBulkDeletePromptExplainsPairedTransfers(t *testing.T) {
	tr := func(k string, args ...any) string {
		switch k {
		case "uxt4.deleteWithTransfers":
			return fmt.Sprintf("Delete %d selected transactions plus %d linked transfer legs (%d entries total)?", args...)
		case "uxt4.deleteWithTransfersOne":
			return fmt.Sprintf("Delete %d selected transaction plus 1 linked transfer leg (%d entries total)?", args...)
		default:
			return k
		}
	}
	tn := func(one, many string, n int, _ ...any) string {
		if n == 1 {
			return fmt.Sprintf("Delete %d transaction?", n)
		}
		return fmt.Sprintf("Delete %d transactions?", n)
	}

	if got := BulkDeletePrompt(3, 3, tr, tn); got != "Delete 3 transactions?" {
		t.Fatalf("no transfers prompt = %q", got)
	}
	if got := BulkDeletePrompt(2813, 3298, tr, tn); !strings.Contains(got, "2813") || !strings.Contains(got, "485") || !strings.Contains(got, "3298") {
		t.Fatalf("with transfers prompt = %q", got)
	}
	if got := BulkDeletePrompt(1, 2, tr, tn); !strings.Contains(got, "1 linked transfer leg") || !strings.Contains(got, "2 entries total") {
		t.Fatalf("single transfer leg prompt = %q", got)
	}
}
