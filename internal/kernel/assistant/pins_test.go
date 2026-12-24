// SPDX-License-Identifier: MIT

package assistant

import (
	"encoding/json"
	"errors"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
)

func TestKeptAnswersAbsentWhenEmpty(t *testing.T) {
	h := household(t)
	h.put(t, "c1", "q1", "what is our net worth")

	page := must(h.Page(t.Context(), View{}))(t)
	if page.Total != 1 || len(page.Conversations) != 1 || page.Conversations[0].Kept {
		t.Fatalf("unexpected page without pins: %+v", page)
	}
	if _, err := h.Conversation(t.Context(), keptID); !errors.Is(err, kernel.ErrNotFound) {
		t.Fatalf("Conversation(%q) without pins = %v, want ErrNotFound", keptID, err)
	}
	if _, err := h.Remove(t.Context(), keptID); !errors.Is(err, kernel.ErrNotFound) {
		t.Fatalf("Remove(%q) without pins = %v, want ErrNotFound", keptID, err)
	}
}

func TestKeptAnswersReadOnlyAndContract(t *testing.T) {
	h := household(t)
	older := time.Date(2026, time.January, 5, 14, 0, 0, 0, time.UTC)
	newer := time.Date(2026, time.March, 10, 18, 30, 0, 0, time.UTC)
	kerneltest.Seed(t, h.Fixture, kernel.SavedInsights,
		domain.SavedInsight{ID: "pin-newer", Text: "Groceries stayed under budget in March.", CreatedAt: newer},
		domain.SavedInsight{ID: "pin-undated", Text: "Emergency fund covers four months."},
		domain.SavedInsight{ID: "pin-older", Text: "Subscriptions were $80 in January.", CreatedAt: older},
	)
	// Seed an older and a newer real conversation to test ordering in Page.Conversations.
	h.do(t, func(tx *kernel.Tx) error {
		for _, c := range []domain.Conversation{
			{ID: "c-newest", Title: "Newest chat", CreatedAt: time.Date(2026, time.March, 15, 12, 0, 0, 0, time.UTC), UpdatedAt: time.Date(2026, time.March, 15, 12, 0, 0, 0, time.UTC)},
			{ID: "c-oldest", Title: "Oldest chat", CreatedAt: time.Date(2026, time.February, 1, 12, 0, 0, 0, time.UTC), UpdatedAt: time.Date(2026, time.February, 1, 12, 0, 0, 0, time.UTC)},
		} {
			if err := kernel.Put(tx, kernel.Conversations, c); err != nil {
				return err
			}
		}
		return nil
	})

	beforeDump := h.Store.Dump()
	beforeHistory := kerneltest.All(t, h.Fixture, kernel.History)

	page := must(h.Page(t.Context(), View{}))(t)
	if page.Total != 3 || len(page.Conversations) != 3 {
		t.Fatalf("page total/len = %d/%d, want 3/3: %+v", page.Total, len(page.Conversations), page.Conversations)
	}
	if ids := []string{page.Conversations[0].ID, page.Conversations[1].ID, page.Conversations[2].ID}; !slices.Equal(ids, []string{"c-newest", keptID, "c-oldest"}) {
		t.Fatalf("conversation order = %v, want [c-newest %s c-oldest]", ids, keptID)
	}
	line := page.Conversations[1]
	if !line.Kept || line.Title != "" || line.Helper != "" || !line.At.Equal(newer) || line.At.Location() != h.Clock.Now().Location() {
		t.Fatalf("kept line = %+v", line)
	}

	// Search matches text inside pins and preserves Total even when pins do not match.
	found := must(h.Page(t.Context(), View{Words: "emergency"}))(t)
	if found.Total != 3 || len(found.Conversations) != 1 || !found.Conversations[0].Kept || !strings.Contains(found.Conversations[0].Found, "Emergency fund") {
		t.Fatalf("search hit = %+v", found)
	}
	missed := must(h.Page(t.Context(), View{Words: "nonexistent-phrase"}))(t)
	if missed.Total != 3 || len(missed.Conversations) != 0 {
		t.Fatalf("search miss = %+v", missed)
	}

	// Open the Kept answers conversation and check every contract field.
	conv := must(h.Conversation(t.Context(), keptID))(t)
	if conv.ID != keptID || !conv.Kept || conv.Title != "" || conv.Helper != "" {
		t.Fatalf("conversation header = %+v", conv)
	}
	if conv.Share != Nothing || conv.Moved || !conv.CanEdit {
		t.Fatalf("conversation flags = Share:%q Moved:%v CanEdit:%v", conv.Share, conv.Moved, conv.CanEdit)
	}
	if len(conv.Messages) != 3 {
		t.Fatalf("len(Messages) = %d, want 3", len(conv.Messages))
	}
	// Undated first (zero time), then older, then newer; IDs are the pin IDs.
	wantIDs := []string{"pin-undated", "pin-older", "pin-newer"}
	for i, m := range conv.Messages {
		if m.ID != wantIDs[i] || m.By != ByKept || m.State != Done || m.Needs != Nothing || m.Share != Nothing || m.Says != nil || m.Proposal != nil || m.Problem != nil || m.Service != "" {
			t.Errorf("message[%d] = %+v", i, m)
		}
	}
	// Zero CreatedAt must remain strictly zero after timezone conversion (not 0000-12-31 in UTC-5).
	if m := conv.Messages[0]; !m.At.IsZero() || m.At != (time.Time{}) {
		t.Errorf("undated pin At = %v (%#v), want strict zero time", m.At, m.At)
	}
	if m := conv.Messages[1]; !m.At.Equal(older) || m.At.Location() != h.Clock.Now().Location() {
		t.Errorf("older pin At = %v, want %v in %v", m.At, older, h.Clock.Now().Location())
	}
	if m := conv.Messages[2]; !m.At.Equal(newer) || m.At.Location() != h.Clock.Now().Location() {
		t.Errorf("newer pin At = %v, want %v in %v", m.At, newer, h.Clock.Now().Location())
	}

	// Rule 11: reading Kept answers must not mutate any stored record or history.
	if afterDump := h.Store.Dump(); !reflect.DeepEqual(beforeDump, afterDump) {
		t.Fatalf("reading changed store:\nbefore=%+v\nafter=%+v", beforeDump, afterDump)
	}
	if afterHistory := kerneltest.All(t, h.Fixture, kernel.History); !reflect.DeepEqual(beforeHistory, afterHistory) {
		t.Fatalf("reading changed history: %d -> %d", len(beforeHistory), len(afterHistory))
	}
}

func TestKeptAnswersUndatedSortsLast(t *testing.T) {
	h := household(t)
	kerneltest.Seed(t, h.Fixture, kernel.SavedInsights,
		domain.SavedInsight{ID: "pin-no-date", Text: "An undated insight."},
	)
	h.do(t, func(tx *kernel.Tx) error {
		return kernel.Put(tx, kernel.Conversations, domain.Conversation{
			ID: "c-dated", Title: "Dated chat",
			CreatedAt: time.Date(2025, time.January, 1, 0, 0, 0, 0, time.UTC),
			UpdatedAt: time.Date(2025, time.January, 1, 0, 0, 0, 0, time.UTC),
		})
	})
	page := must(h.Page(t.Context(), View{}))(t)
	if len(page.Conversations) != 2 || page.Conversations[0].ID != "c-dated" || page.Conversations[1].ID != keptID {
		t.Fatalf("order = %+v, want c-dated before undated kept answers", page.Conversations)
	}
	if at := page.Conversations[1].At; !at.IsZero() || at != (time.Time{}) {
		t.Fatalf("undated line At = %v (%#v), want strict zero time", at, at)
	}
}

func TestKeptAnswersRefusedByMutators(t *testing.T) {
	check := func(t *testing.T, withPins bool) {
		t.Helper()
		h := household(t)
		h.put(t, "c-real", "q-real", "what is our net worth")
		if withPins {
			kerneltest.Seed(t, h.Fixture, kernel.SavedInsights,
				domain.SavedInsight{ID: "pin-1", Text: "Old kept answer.", CreatedAt: day(2, 1)},
			)
		}
		beforeDump := h.Store.Dump()
		beforeHistory := kerneltest.All(t, h.Fixture, kernel.History)

		if _, err := h.Ask(t.Context(), Question{ID: "q1", AnswerID: "a1", ConversationID: keptID, Text: "hello"}); !errors.Is(err, kernel.ErrInvalid) {
			t.Errorf("Ask(keptID) = %v, want ErrInvalid", err)
		}
		if _, err := h.Rename(t.Context(), Title{ConversationID: keptID, Title: "My Pins"}); !errors.Is(err, kernel.ErrInvalid) {
			t.Errorf("Rename(keptID) = %v, want ErrInvalid", err)
		}
		if _, err := h.Allow(t.Context(), keptID, Totals); !errors.Is(err, kernel.ErrInvalid) {
			t.Errorf("Allow(keptID) = %v, want ErrInvalid", err)
		}
		if _, err := h.Preview(t.Context(), keptID, Totals); !errors.Is(err, kernel.ErrInvalid) {
			t.Errorf("Preview(keptID) = %v, want ErrInvalid", err)
		}
		if _, err := h.Send(t.Context(), Sending{MessageID: keptID, Share: Totals}, nil); !errors.Is(err, kernel.ErrInvalid) {
			t.Errorf("Send(keptID, Totals) = %v, want ErrInvalid", err)
		}
		if _, err := h.Send(t.Context(), Sending{MessageID: keptID}, nil); !errors.Is(err, kernel.ErrInvalid) {
			t.Errorf("Send(keptID, Nothing) = %v, want ErrInvalid", err)
		}
		if withPins {
			if _, err := h.Ask(t.Context(), Question{ID: "q2", AnswerID: "a2", ConversationID: "c-real", Replaces: "pin-1", Text: "replace pin"}); !errors.Is(err, kernel.ErrInvalid) {
				t.Errorf("Ask(Replaces: pin-1) = %v, want ErrInvalid", err)
			}
			if _, err := h.Preview(t.Context(), "pin-1", Totals); !errors.Is(err, kernel.ErrInvalid) {
				t.Errorf("Preview(pin-1) = %v, want ErrInvalid", err)
			}
			if _, err := h.Send(t.Context(), Sending{MessageID: "pin-1", Share: Totals}, nil); !errors.Is(err, kernel.ErrInvalid) {
				t.Errorf("Send(pin-1) = %v, want ErrInvalid", err)
			}
			if _, err := h.Allow(t.Context(), "pin-1", Totals); !errors.Is(err, kernel.ErrInvalid) {
				t.Errorf("Allow(pin-1) = %v, want ErrInvalid", err)
			}
		}

		if len(h.service.asked) != 0 {
			t.Fatalf("AI service was called %d times", len(h.service.asked))
		}
		if afterDump := h.Store.Dump(); !reflect.DeepEqual(beforeDump, afterDump) {
			t.Fatalf("refused calls mutated store:\nbefore=%+v\nafter=%+v", beforeDump, afterDump)
		}
		if afterHistory := kerneltest.All(t, h.Fixture, kernel.History); !reflect.DeepEqual(beforeHistory, afterHistory) {
			t.Fatalf("refused calls wrote history")
		}
	}

	t.Run("without_pins", func(t *testing.T) { check(t, false) })
	t.Run("with_pins", func(t *testing.T) { check(t, true) })
}

func TestKeptAnswersRemoveUndoAndPermissions(t *testing.T) {
	h := household(t)
	pins := []domain.SavedInsight{
		{ID: "pin-1", Text: "First kept answer.", CreatedAt: day(1, 10)},
		{ID: "pin-2", Text: "Second kept answer."},
	}
	kerneltest.Seed(t, h.Fixture, kernel.SavedInsights, pins...)

	// A viewer cannot remove household kept answers.
	h.Identity.Become(domain.RoleViewer)
	viewerConv := must(h.Conversation(t.Context(), keptID))(t)
	if viewerConv.CanEdit {
		t.Fatalf("viewer CanEdit = true, want false")
	}
	if _, err := h.Remove(t.Context(), keptID); !errors.Is(err, kernel.ErrForbidden) {
		t.Fatalf("viewer Remove = %v, want ErrForbidden", err)
	}
	if got := kerneltest.All(t, h.Fixture, kernel.SavedInsights); len(got) != 2 {
		t.Fatalf("viewer Remove deleted pins: %+v", got)
	}

	// An editor removes all pins in one undoable command.
	h.Identity.Become(domain.RoleOwner)
	receipt := must(h.Remove(t.Context(), keptID))(t)
	if receipt.Final != "" {
		t.Fatalf("Remove receipt.Final = %q, want empty (undoable)", receipt.Final)
	}
	if got := kerneltest.All(t, h.Fixture, kernel.SavedInsights); len(got) != 0 {
		t.Fatalf("pins remain after Remove: %+v", got)
	}
	if _, err := h.Conversation(t.Context(), keptID); !errors.Is(err, kernel.ErrNotFound) {
		t.Fatalf("Conversation right after Remove = %v, want ErrNotFound", err)
	}
	if page := must(h.Page(t.Context(), View{}))(t); page.Total != 0 || len(page.Conversations) != 0 {
		t.Fatalf("Page right after Remove = %+v", page)
	}

	// Undoing brings all pins back.
	must(h.Undo(t.Context(), receipt))(t)
	back := must(h.Conversation(t.Context(), keptID))(t)
	if len(back.Messages) != 2 {
		t.Fatalf("after Undo got %d messages, want 2", len(back.Messages))
	}
}

func TestKeptAnswersAvoidsCollisionWithStoredConversationID(t *testing.T) {
	h := household(t)
	h.do(t, func(tx *kernel.Tx) error {
		return kernel.Put(tx, kernel.Conversations, domain.Conversation{
			ID: keptID, Title: "Existing chat with same id",
			CreatedAt: day(3, 1), UpdatedAt: day(3, 1),
		})
	})
	kerneltest.Seed(t, h.Fixture, kernel.SavedInsights,
		domain.SavedInsight{ID: "pin-1", Text: "Pinned insight text.", CreatedAt: day(3, 2)},
	)

	page := must(h.Page(t.Context(), View{}))(t)
	if page.Total != 2 || len(page.Conversations) != 2 {
		t.Fatalf("page = %+v, want 2 distinct lines", page)
	}
	if page.Conversations[0].ID == page.Conversations[1].ID {
		t.Fatalf("duplicate line IDs in page: %+v", page.Conversations)
	}
	var keptLine Line
	for _, line := range page.Conversations {
		if line.Kept {
			keptLine = line
		}
	}
	if keptLine.ID == "" || keptLine.ID == keptID {
		t.Fatalf("keptLine = %+v, want disambiguated id", keptLine)
	}

	realConv := must(h.Conversation(t.Context(), keptID))(t)
	if realConv.Kept || realConv.Title != "Existing chat with same id" {
		t.Fatalf("real conversation = %+v", realConv)
	}
	keptConv := must(h.Conversation(t.Context(), keptLine.ID))(t)
	if !keptConv.Kept || len(keptConv.Messages) != 1 || keptConv.Messages[0].ID != "pin-1" {
		t.Fatalf("kept conversation = %+v", keptConv)
	}
	if _, err := h.Ask(t.Context(), Question{ID: "q", AnswerID: "a", ConversationID: keptLine.ID, Text: "hi"}); !errors.Is(err, kernel.ErrInvalid) {
		t.Fatalf("Ask on disambiguated kept id = %v, want ErrInvalid", err)
	}

	// Removing Kept answers leaves the real conversation intact.
	must(h.Remove(t.Context(), keptLine.ID))(t)
	if _, err := h.Conversation(t.Context(), keptLine.ID); !errors.Is(err, kernel.ErrNotFound) {
		t.Fatalf("disambiguated kept id after remove = %v, want ErrNotFound", err)
	}
	if still := must(h.Conversation(t.Context(), keptID))(t); still.Title != "Existing chat with same id" {
		t.Fatalf("real conversation damaged: %+v", still)
	}
}

func TestKeptAnswersNeverSentToAIService(t *testing.T) {
	h := household(t)
	secret := "SECRET-KEPT-PIN-948271"
	kerneltest.Seed(t, h.Fixture, kernel.SavedInsights,
		domain.SavedInsight{ID: "pin-secret", Text: "Confidential note: " + secret, CreatedAt: day(3, 5)},
	)
	h.put(t, "c1", "q1", "why is the sky blue")
	preview := must(h.Preview(t.Context(), "q1-a", Detail))(t)
	must(h.Send(t.Context(), Sending{MessageID: "q1-a", Share: Detail, Stamp: preview.Stamp}, nil))(t)
	if len(h.service.asked) != 1 {
		t.Fatalf("expected 1 AI request, got %d", len(h.service.asked))
	}
	raw, err := json.Marshal(h.service.asked[0])
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), secret) {
		t.Fatalf("kept answer text leaked into AI request: %s", raw)
	}
}
