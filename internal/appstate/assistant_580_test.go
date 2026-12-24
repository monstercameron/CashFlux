// SPDX-License-Identifier: MIT

package appstate

import (
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
)

func TestDeleteSavedInsightUndo(t *testing.T) {
	created := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)
	a := newTestAppAt(t, created)
	want := domain.SavedInsight{ID: "pin-undo-1", Text: "Groceries were $412.", CreatedAt: created}
	if err := a.PutSavedInsight(want); err != nil {
		t.Fatalf("PutSavedInsight: %v", err)
	}
	restore, err := a.DeleteSavedInsightUndo(want.ID)
	if err != nil {
		t.Fatalf("DeleteSavedInsightUndo: %v", err)
	}
	if restore == nil {
		t.Fatal("expected restore function for deleted saved insight")
	}
	if len(a.SavedInsights()) != 0 {
		t.Fatalf("expected 0 saved insights after delete, got %d", len(a.SavedInsights()))
	}
	if err := restore(); err != nil {
		t.Fatalf("restore: %v", err)
	}
	got := a.SavedInsights()
	if len(got) != 1 || got[0].ID != want.ID || got[0].Text != want.Text || !got[0].CreatedAt.Equal(want.CreatedAt) {
		t.Fatalf("restored saved insight = %+v, want %+v", got, want)
	}
	// Deleting a missing ID returns nil restore.
	missing, err := a.DeleteSavedInsightUndo("no-such-pin")
	if err != nil || missing != nil {
		t.Fatalf("missing delete = (%t, %v), want (false, nil)", missing != nil, err)
	}
}

func TestDeleteConversationUndo(t *testing.T) {
	created := time.Date(2026, 12, 2, 9, 0, 0, 0, time.UTC)
	a := newTestAppAt(t, created)
	want := domain.Conversation{
		ID:        "conv-undo-1",
		Title:     "Food budget",
		CreatedAt: created,
		UpdatedAt: created,
		Messages:  []domain.ChatMessage{{ID: "m1", Role: "user", Text: "How much did we spend?", CreatedAt: created}},
	}
	if err := a.PutConversation(want); err != nil {
		t.Fatalf("PutConversation: %v", err)
	}
	restore, err := a.DeleteConversationUndo(want.ID)
	if err != nil {
		t.Fatalf("DeleteConversationUndo: %v", err)
	}
	if restore == nil {
		t.Fatal("expected restore function for deleted conversation")
	}
	if len(a.Conversations()) != 0 {
		t.Fatalf("expected 0 conversations after delete, got %d", len(a.Conversations()))
	}
	if err := restore(); err != nil {
		t.Fatalf("restore: %v", err)
	}
	got := a.Conversations()
	if len(got) != 1 || got[0].ID != want.ID || got[0].Title != want.Title || len(got[0].Messages) != 1 || got[0].Messages[0].Text != want.Messages[0].Text {
		t.Fatalf("restored conversation = %+v, want %+v", got, want)
	}
	missing, err := a.DeleteConversationUndo("no-such-conv")
	if err != nil || missing != nil {
		t.Fatalf("missing delete = (%t, %v), want (false, nil)", missing != nil, err)
	}
}
