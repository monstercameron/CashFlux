// SPDX-License-Identifier: MIT

package websync

import (
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/auditlog"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/store"
)

// A whole copy without a conversation that is here says nothing about why. Only one that takes commands with it comes
// from a choice.
func TestATalkWentByAChoiceOnlyWithCommands(t *testing.T) {
	now := time.Date(2026, 3, 18, 12, 0, 0, 0, time.UTC)
	before := store.Dataset{Conversations: []domain.Conversation{{ID: "talk", Title: "Food in March", Messages: []domain.ChatMessage{{ID: "m1", Role: "user", Text: "How much?", CreatedAt: now}}}}}
	if told, _ := droppedBySnapshot(before, store.Dataset{}, nil, now); len(told) != 0 {
		t.Errorf("a conversation that somebody removed is told as %+v", told)
	}
	before.AuditEntries = []auditlog.Entry{{ID: "a", At: now, Command: "transactions.edit", Changes: auditlog.Changes{{Table: "transactions", ID: "x"}}}}
	told, _ := droppedBySnapshot(before, store.Dataset{}, nil, now)
	if at := len(told) - 1; at < 1 || told[at].Kind != "conversation" || told[at].Name != "Food in March" {
		t.Errorf("the choice is told as %+v", told)
	}
}
