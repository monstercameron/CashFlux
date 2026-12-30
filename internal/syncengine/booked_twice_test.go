// SPDX-License-Identifier: MIT

package syncengine

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/auditlog"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/money"
)

// Two imports book the same payment when only the import is another one. What differs otherwise somebody chose, and
// a payment that is gone was deleted by somebody.
func TestPaymentsThatBothSidesBooked(t *testing.T) {
	row := func(importID, category, note string) json.RawMessage {
		return workedJSON(t, domain.Transaction{ID: "import-1", AccountID: "chk", Desc: "Shop", Amount: money.New(-80_00, "USD"),
			CategoryID: category, Note: note, Source: domain.TxnSourceImported, SourceDocID: importID})
	}
	at := time.Date(2026, 5, 1, 12, 0, 0, 0, time.UTC)
	entry := func(id, command string, minutes int, before, after json.RawMessage) auditlog.Entry {
		e := entryOf(id, command, kernel.Change{Table: transactionTable, ID: "import-1", Before: before, After: after})
		e.At = at.Add(time.Duration(minutes) * time.Minute)
		return e
	}
	dropped := entry("edit", "transactions.edit", 1, row("a", "", ""), row("a", "", "mine"))
	dropped.Dropped = true
	theirs := []auditlog.Entry{entry("two", importCommand, 0, nil, row("b", "", ""))}
	for name, c := range map[string]struct {
		mine []auditlog.Entry
		now  json.RawMessage
		want bool
	}{
		"the same line":            {[]auditlog.Entry{entry("one", importCommand, 0, nil, row("a", "", ""))}, row("a", "", ""), true},
		"changed after the import": {[]auditlog.Entry{entry("edit", "transactions.edit", 1, row("a", "", ""), row("a", "food", "mine")), entry("one", importCommand, 0, nil, row("a", "", ""))}, row("a", "food", "mine"), true},
		"chosen in the review":     {[]auditlog.Entry{entry("one", importCommand, 0, nil, row("a", "food", ""))}, row("a", "food", ""), false},
		"deleted since":            {[]auditlog.Entry{entry("one", importCommand, 0, nil, row("a", "", ""))}, nil, false},
		"nobody knows what it was": {[]auditlog.Entry{entry("one", importCommand, 0, nil, row("a", "", "")), dropped}, row("a", "", "mine"), false},
		"typed in":                 {[]auditlog.Entry{entry("one", "transactions.add", 0, nil, row("a", "", ""))}, row("a", "", ""), false},
		"one import":               {theirs, row("b", "", ""), false},
	} {
		got := bookedByBoth(c.mine, theirs, func(string) (json.RawMessage, error) { return c.now, nil }, func(string) (json.RawMessage, error) { return row("b", "", ""), nil })
		if got[RecordKey{Table: transactionTable, ID: "import-1"}] != c.want {
			t.Errorf("%s: got %v, want %v", name, got, c.want)
		}
	}
}
