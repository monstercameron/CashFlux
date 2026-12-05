// SPDX-License-Identifier: MIT

package dedupe

import (
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
)

func TestFilterGroupsBySourceDoc173(t *testing.T) {
	txns := map[string]domain.Transaction{
		"stmt-1":  {ID: "stmt-1", AccountID: "chk", SourceDocID: "doc-new"},
		"old-1":   {ID: "old-1", AccountID: "chk", SourceDocID: ""},
		"card-1":  {ID: "card-1", AccountID: "cc", SourceDocID: "doc-old"},
		"card-2":  {ID: "card-2", AccountID: "cc", SourceDocID: ""},
	}
	groups := []Group{
		{IDs: []string{"card-1", "card-2"}}, // unrelated credit-card duplicate
		{IDs: []string{"old-1", "stmt-1"}},  // involves doc-new + existing ledger counterpart
	}
	scoped := FilterGroupsBySourceDoc(groups, txns, "doc-new")
	if len(scoped) != 1 || scoped[0].IDs[1] != "stmt-1" {
		t.Fatalf("scoped = %+v, want only group containing stmt-1", scoped)
	}
	// Statement with zero matching duplicates returns empty slice.
	if none := FilterGroupsBySourceDoc(groups, txns, "doc-clean"); len(none) != 0 {
		t.Fatalf("clean doc scoped = %+v, want empty", none)
	}
}
