// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package assistant

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/router"
	"github.com/monstercameron/GoWebFrameWerks/rx"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel/assistant"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/webui/design"
	"github.com/monstercameron/CashFlux/internal/webui/webuitest"
)

func TestMessagesMatchesLegacyAndAvoidsPerTokenRebuilds(t *testing.T) {
	today := time.Date(2026, 12, 24, 0, 0, 0, 0, time.UTC)
	msgs := []assistant.Message{
		{ID: "q1", By: assistant.ByPerson, Text: "Refund status in EUR?"},
		{ID: "a1", By: assistant.ByDevice, Says: []assistant.Fact{{Kind: assistant.StartAfford, Amount: money.New(12500, "EUR"), Day: today}}},
		{ID: "q2", By: assistant.ByPerson, Text: "Compare archived checking and future bills"},
		{ID: "a2", By: assistant.ByService, Text: "Initial", State: assistant.Done},
	}
	var p *page
	var gotList []widgets.ConversationMessage
	var listRuns int
	var streamingText string

	_ = webuitest.New(t).Open(t, "/assistant", "/assistant?open=t1", func(ctx context.Context, rc *router.Context) h.Node {
		p = &page{
			rc: rc, replaces: rx.New(""), coming: rx.New(coming{}),
		}
		p.comingID = rx.NewMemo(ctx, func(t *rx.Track) string { return p.coming.Get(t).id })
		p.talk = design.ReadNow(ctx, func(context.Context) (talk, error) {
			return talk{
				id: "t1",
				Conversation: assistant.Conversation{
					ID: "t1", Today: today, Messages: msgs,
					Service: assistant.Service{Name: "Test AI", State: assistant.Ready},
				},
			}, nil
		})
		get := p.messages(ctx)
		rx.WatchSync(ctx, func(t *rx.Track) {
			listRuns++
			gotList = get(t)
		})
		rx.WatchSync(ctx, func(t *rx.Track) {
			streamingText = p.message(t, "a2").Text
		})
		return h.Div()
	}, Copy)

	// Verify exact parity with legacy lookup for non-streaming state.
	if len(gotList) != len(msgs) {
		t.Fatalf("got %d messages, want %d", len(gotList), len(msgs))
	}
	for i, m := range msgs {
		if wantID := entryID(m); gotList[i].ID != wantID {
			t.Errorf("[%d] id = %q, want %q", i, gotList[i].ID, wantID)
		}
		if gotList[i].Status != widgets.ConversationComplete {
			t.Errorf("[%d] status = %v, want complete", i, gotList[i].Status)
		}
	}
	runsBefore := listRuns

	// Start streaming: list rebuilds once for streaming state transition.
	p.coming.Set(coming{id: "a2", text: "Chunk 1"})
	if streamingText != "Chunk 1" {
		t.Fatalf("streamingText = %q, want %q", streamingText, "Chunk 1")
	}
	runsAfterStart := listRuns

	// Additional streaming chunks MUST update only the streaming message, NOT rebuild p.messages.
	p.coming.Set(coming{id: "a2", text: "Chunk 1 Chunk 2"})
	p.coming.Set(coming{id: "a2", text: "Chunk 1 Chunk 2 Chunk 3"})
	if streamingText != "Chunk 1 Chunk 2 Chunk 3" {
		t.Fatalf("streamingText = %q, want final text", streamingText)
	}
	if listRuns != runsAfterStart {
		t.Fatalf("p.messages rebuilt on streaming chunks: before=%d afterStart=%d afterChunks=%d", runsBefore, runsAfterStart, listRuns)
	}
	// Check completed message content stayed identical.
	if i := slices.IndexFunc(gotList, func(m widgets.ConversationMessage) bool { return m.ID == "q1@person" }); i < 0 || gotList[i].Content != "Refund status in EUR?" {
		t.Fatalf("q1 corrupted: %+v", gotList)
	}
}
