// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package assistant_test

import (
	"context"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/assistant"
	"github.com/monstercameron/CashFlux/internal/money"
	page "github.com/monstercameron/CashFlux/internal/webui/pages/assistant"
)

type keptAPI struct {
	assistant.API
	removed atomic.Value // the page removes in the background
}

func (k *keptAPI) Page(ctx context.Context, view assistant.View) (assistant.Page, error) {
	out, err := k.API.Page(ctx, view)
	if err != nil {
		return out, err
	}
	out.Conversations = append([]assistant.Line{{ID: "kept-answers", Kept: true, At: time.Time{}}}, out.Conversations...)
	out.Total++
	return out, nil
}

func (k *keptAPI) Conversation(ctx context.Context, id string) (assistant.Conversation, error) {
	if id != "kept-answers" {
		return k.API.Conversation(ctx, id)
	}
	return assistant.Conversation{
		ID:      "kept-answers",
		Kept:    true,
		Today:   time.Date(2026, 12, 24, 0, 0, 0, 0, time.UTC),
		Share:   assistant.Nothing,
		Service: assistant.Service{State: assistant.Ready, Name: "OpenAI"},
		CanEdit: true,
		Messages: []assistant.Message{
			{ID: "pin-1", By: assistant.ByKept, Text: "Groceries averaged $412 in autumn.", State: assistant.Done},
		},
	}, nil
}

func (k *keptAPI) Explain(ctx context.Context, id string) (assistant.Explanation, error) {
	if id == "pin-1" {
		return assistant.Explanation{}, kernel.ErrNotFound
	}
	return k.API.Explain(ctx, id)
}

func (k *keptAPI) Remove(_ context.Context, id string) (kernel.Receipt, error) {
	k.removed.Store(id)
	return kernel.Receipt{Command: "assistant.remove"}, nil
}

func TestKeptAnswersConversation(t *testing.T) {
	api := &keptAPI{API: page.Example()}

	// In the conversation list, Kept answers has its own title and an undated pin shows no fake year 1 date.
	s := open(t, api, "/assistant")
	s.WaitFor("kept title in list", has(s, "Kept answers"))
	if strings.Contains(s.Text(), "0001") || strings.Contains(s.Text(), "Jan 1, 1") {
		t.Errorf("undated kept conversation rendered a bogus date: %s", s.Text())
	}

	// Open Kept answers: read-only, titled, proper author, no AI attribution, no composer, no Rename/Share/Why, Download & Delete kept.
	s = open(t, api, "/assistant?open=kept-answers")
	s.WaitFor("kept header title", func() bool { return s.Title() == "Kept answers" })
	s.WaitFor("kept answer body", has(s, "Groceries averaged $412 in autumn."))
	s.WaitFor("kept author", has(s, "Kept from an earlier version"))
	if has(s, "From OpenAI")() || has(s, "From an AI service")() {
		t.Errorf("kept answer was attributed to an AI service: %s", s.Text())
	}
	if len(s.QueryAll("textarea")) != 0 {
		t.Error("kept answers should not show a question box")
	}
	if strings.Contains(s.Text(), "How I got this") {
		t.Error("kept answers should not offer How I got this")
	}
	if s.Find("button", "Copy answer 1") == nil {
		t.Error("kept answers should still offer Copy")
	}
	s.Press("button", "More")
	s.WaitFor("menu items", func() bool { return len(s.QueryAll(`[role="menuitem"]`)) > 0 })
	var items []string
	for _, el := range s.QueryAll(`[role="menuitem"]`) {
		items = append(items, strings.TrimSpace(el.Text()))
	}
	joined := strings.Join(items, "|")
	if strings.Contains(joined, "Rename") {
		t.Errorf("kept answers should not offer Rename: %s", joined)
	}
	if strings.Contains(joined, "Change") {
		t.Errorf("kept answers should not offer Change share: %s", joined)
	}
	if !strings.Contains(joined, "Download") {
		t.Errorf("kept answers should offer Download: %s", joined)
	}
	s.Press("menuitem", "Delete")
	s.WaitFor("kept delete called", func() bool { return api.removed.Load() == "kept-answers" })
}

type legacyAPI struct {
	assistant.API
}

func (l *legacyAPI) Conversation(ctx context.Context, id string) (assistant.Conversation, error) {
	if id == "conv-legacy" {
		return assistant.Conversation{
			ID:      "conv-legacy",
			Title:   "Old talk",
			Today:   time.Date(2026, 12, 24, 0, 0, 0, 0, time.UTC),
			Share:   assistant.Nothing,
			Service: assistant.Service{State: assistant.Ready, Name: "OpenAI"},
			CanEdit: true,
			Messages: []assistant.Message{
				{ID: "q1", By: assistant.ByPerson, Text: "What happened?", State: assistant.Done},
				{ID: "a1", By: assistant.ByDevice, Text: "Saved **legacy** answer text.", State: assistant.Done},
			},
		}, nil
	}
	if id == "conv-single-day" {
		yday := time.Date(2026, 12, 23, 0, 0, 0, 0, time.UTC)
		return assistant.Conversation{
			ID:      "conv-single-day",
			Title:   "Yesterday",
			Today:   time.Date(2026, 12, 24, 0, 0, 0, 0, time.UTC),
			Share:   assistant.Nothing,
			Service: assistant.Service{State: assistant.Ready, Name: "OpenAI"},
			CanEdit: true,
			Messages: []assistant.Message{
				{ID: "q1", By: assistant.ByPerson, Text: "What did I spend yesterday?", State: assistant.Done},
				{ID: "a1", By: assistant.ByDevice, State: assistant.Done, Says: []assistant.Fact{
					{Kind: assistant.SaySpent, Name: "Coffee", Amount: money.New(500, "USD"), Day: yday, Until: yday},
				}},
			},
		}, nil
	}
	return l.API.Conversation(ctx, id)
}

func TestLegacyDeviceTextAndSingleDayWording(t *testing.T) {
	api := &legacyAPI{API: &keptAPI{API: page.Example()}}

	// S3-02: ByDevice message with empty Says and populated Text renders its Text.
	s := open(t, api, "/assistant?open=conv-legacy")
	s.WaitFor("legacy text", has(s, "Saved legacy answer text."))

	// S3-12: single-day range says "yesterday" instead of "from yesterday to yesterday".
	s = open(t, api, "/assistant?open=conv-single-day")
	s.WaitFor("single day text", has(s, "You spent $5 on Coffee yesterday."))
	if strings.Contains(s.Text(), "from yesterday to yesterday") {
		t.Errorf("unexpected repeated range wording: %s", s.Text())
	}
}

func TestSwitchingBetweenKeptAndNormalConversation(t *testing.T) {
	api := &keptAPI{API: page.Example()}
	s := open(t, api, "/assistant?open=kept-answers")
	s.WaitFor("kept view", has(s, "Kept from an earlier version"))
	if len(s.QueryAll("textarea")) != 0 {
		t.Fatal("kept answers should not show a composer")
	}
	// Navigate to a normal conversation from the list.
	s.Press("link", "How to save on food")
	s.WaitFor("normal composer", func() bool { return len(s.QueryAll("textarea")) > 0 })
	// Navigate back to Kept answers.
	s.Press("link", "Kept answers")
	s.WaitFor("kept view again", has(s, "Kept from an earlier version"))
	s.WaitFor("composer gone", func() bool { return len(s.QueryAll("textarea")) == 0 })
}
