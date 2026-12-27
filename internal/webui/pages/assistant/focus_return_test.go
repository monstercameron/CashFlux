// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package assistant_test

import (
	"context"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/kernel/assistant"
	page "github.com/monstercameron/CashFlux/internal/webui/pages/assistant"
)

type slowKeptAPI struct {
	assistant.API
	release chan struct{}
}

func (a slowKeptAPI) Page(ctx context.Context, v assistant.View) (assistant.Page, error) {
	out, err := a.API.Page(ctx, v)
	if err != nil {
		return out, err
	}
	out.Total++
	out.Conversations = append([]assistant.Line{{ID: "kept-answers", Kept: true}}, out.Conversations...)
	return out, nil
}

func (a slowKeptAPI) Conversation(ctx context.Context, id string) (assistant.Conversation, error) {
	if id == "kept-answers" {
		select {
		case <-a.release:
		case <-ctx.Done():
			return assistant.Conversation{}, ctx.Err()
		}
		return assistant.Conversation{
			ID:       "kept-answers",
			Kept:     true,
			Messages: []assistant.Message{{ID: "k1", By: assistant.ByKept, Text: "Saved answer", State: assistant.Done}},
		}, nil
	}
	return a.API.Conversation(ctx, id)
}

// TestOpenSlowKeptConversationKeepsFocus pins the race where opening a read-only kept conversation
// while p.talk still holds stale empty talk{} must not render a doomed live composer textarea that
// steals focus and then unmounts when keptTranscript arrives.
func TestOpenSlowKeptConversationKeepsFocus(t *testing.T) {
	api := slowKeptAPI{API: page.Example(), release: make(chan struct{})}
	s := open(t, api, "/assistant")
	s.WaitFor("kept row", func() bool {
		return len(s.QueryAll(`[data-row="kept-answers"] [data-control="title"]`)) > 0
	})
	s.QueryAll(`[data-row="kept-answers"] [data-control="title"]`)[0].Click()
	s.WaitFor("conversation region", func() bool {
		return len(s.QueryAll(`[role="region"][aria-label="Conversation"]`)) > 0
	})
	s.Flush()
	if len(s.QueryAll(`[role="region"][aria-label="Conversation"] textarea`)) > 0 {
		t.Fatalf("stale live composer rendered while kept-answers was still loading")
	}
	close(api.release)
	s.WaitFor("kept transcript", func() bool {
		return len(s.QueryAll(`#copy-k1`)) > 0
	})
	time.Sleep(10 * time.Millisecond)
	s.Flush()
	if len(s.QueryAll(`[role="region"][aria-label="Conversation"][tabindex="-1"]`)) == 0 {
		t.Fatalf("conversation region lost tabindex=-1 after kept-answers loaded")
	}
	if len(s.QueryAll(`[role="region"][aria-label="Conversation"] textarea`)) > 0 {
		t.Fatalf("kept-answers still shows a live composer textarea")
	}
}

// TestOpenAndCloseConversationKeepsFocus pins R7-specialist-6-3: opening a saved conversation must
// move focus into the conversation instead of dropping to body, and closing it back to the start
// list must return focus to that conversation's row link.
func TestOpenAndCloseConversationKeepsFocus(t *testing.T) {
	s := open(t, page.Example(), "/assistant")
	s.WaitFor("saved conversations", func() bool {
		return len(s.QueryAll(`[data-row] [data-control="title"]`)) > 0
	})
	firstRow := s.QueryAll("[data-row]")[0]
	rowID, _ := firstRow.Attr("data-row")
	link := s.QueryAll(`[data-row] [data-control="title"]`)[0]
	wantTitle := link.Text()

	link.Click()
	s.WaitFor("conversation workbench", func() bool {
		return len(s.QueryAll(`[role="region"][aria-label="Conversation"]`)) > 0
	})
	s.Flush()
	if got := s.FocusedID(); got == "" {
		// If the question box wasn't rendered yet, focus lands on the region itself (tabindex="-1").
		if len(s.QueryAll(`[role="region"][aria-label="Conversation"][tabindex="-1"]`)) == 0 {
			t.Fatalf("after opening conversation %q, focus was lost and region is not focusable", rowID)
		}
	}

	s.Press("button", "All conversations")
	s.WaitFor("start list again", func() bool {
		return len(s.QueryAll(`[data-row="`+rowID+`"] [data-control="title"]`)) > 0
	})
	s.Flush()
	id := s.FocusedID()
	if id == "" {
		t.Fatalf("after closing conversation %q, focus dropped to empty", rowID)
	}
	if got := s.QueryAll("#" + id)[0].Text(); got != wantTitle {
		t.Errorf("after closing conversation %q, focused %q, want %q", rowID, got, wantTitle)
	}
}
