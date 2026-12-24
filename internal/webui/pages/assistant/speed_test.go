// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package assistant

import (
	"context"
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/router"
	"github.com/monstercameron/GoWebFrameWerks/rx"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel/assistant"
	"github.com/monstercameron/CashFlux/internal/webui/design"
	"github.com/monstercameron/CashFlux/internal/webui/webuitest"
)

func TestFiveHundredMessageConversationStreamsWithoutListRebuild(t *testing.T) {
	const total = 500
	today := time.Date(2026, 12, 24, 0, 0, 0, 0, time.UTC)
	msgs := make([]assistant.Message, total)
	for i := range total {
		if i%2 == 0 {
			msgs[i] = assistant.Message{ID: fmt.Sprintf("q%03d", i/2), By: assistant.ByPerson, Text: fmt.Sprintf("Question %d", i/2)}
		} else {
			msgs[i] = assistant.Message{ID: fmt.Sprintf("a%03d", i/2), By: assistant.ByService, Text: fmt.Sprintf("Answer %d", i/2), State: assistant.Done}
		}
	}
	lastID := msgs[total-1].ID

	var p *page
	var gotList []widgets.ConversationMessage
	var listRuns int
	var streamingText string

	_ = webuitest.New(t).Open(t, "/assistant", "/assistant?open=t500", func(ctx context.Context, rc *router.Context) h.Node {
		p = &page{
			rc: rc, replaces: rx.New(""), coming: rx.New(coming{}),
		}
		p.comingID = rx.NewMemo(ctx, func(t *rx.Track) string { return p.coming.Get(t).id })
		p.talk = design.ReadNow(ctx, func(context.Context) (talk, error) {
			return talk{
				id: "t500",
				Conversation: assistant.Conversation{
					ID: "t500", Today: today, Messages: msgs,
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
			streamingText = p.message(t, lastID).Text
		})
		return h.Div()
	}, Copy)

	if len(gotList) != total {
		t.Fatalf("got %d messages, want %d", len(gotList), total)
	}
	for i, m := range msgs {
		if wantID := entryID(m); gotList[i].ID != wantID {
			t.Fatalf("[%d] id = %q, want %q", i, gotList[i].ID, wantID)
		}
	}

	// Start streaming on the 500th message: list rebuilds once for the streaming status transition.
	runsBefore := listRuns
	p.coming.Set(coming{id: lastID, text: "Chunk 1"})
	runsAfterStart := listRuns
	if streamingText != "Chunk 1" {
		t.Fatalf("streamingText = %q, want %q", streamingText, "Chunk 1")
	}

	// Subsequent chunks MUST NOT rebuild the 500-message list.
	for n := 2; n <= 5; n++ {
		next := fmt.Sprintf("Chunk %d", n)
		p.coming.Set(coming{id: lastID, text: next})
		if streamingText != next {
			t.Fatalf("streamingText = %q, want %q", streamingText, next)
		}
	}
	if listRuns != runsAfterStart {
		t.Fatalf("500-message list rebuilt on streaming chunks: before=%d afterStart=%d afterChunks=%d", runsBefore, runsAfterStart, listRuns)
	}
	if i := slices.IndexFunc(gotList, func(m widgets.ConversationMessage) bool { return m.ID == "q000@person" }); i < 0 || gotList[i].Content != "Question 0" {
		t.Fatalf("first message corrupted: %+v", gotList[0])
	}
}
