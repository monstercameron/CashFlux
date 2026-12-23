// SPDX-License-Identifier: MIT

package aiservice

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"testing"

	"github.com/monstercameron/CashFlux/internal/ai"
	"github.com/monstercameron/CashFlux/internal/kernel/assistant"
)

var question = assistant.Request{Model: "m", Rules: "Be brief.", Data: `{"today":"2026-03-18"}`, Longest: 100,
	Turns: []assistant.Turn{{By: assistant.ByPerson, Text: "Hello"}, {By: assistant.ByService, Text: "Hi"}},
	Tools: []assistant.Tool{{Name: "add_task", Says: "Propose a to-do.", Input: json.RawMessage(`{"type":"object"}`)}}}

func TestTalk(t *testing.T) {
	var said []ai.Message
	var offered []ai.Tool
	send := func(messages []ai.Message, tools []ai.Tool, piece func(string), done func(ai.Message, ai.Usage), _ func(ai.Failure)) func() {
		said, offered = messages, tools
		piece("You ")
		piece("spent")
		call := ai.ToolCall{}
		call.Function.Name, call.Function.Arguments = "add_task", `{"title":"Look"}`
		done(ai.Message{Content: "You spent $5.", ToolCalls: []ai.ToolCall{call}}, ai.Usage{PromptTokens: 7, CompletionTokens: 3, TotalTokens: 10})
		return func() { t.Error("it was not stopped") }
	}
	got, err := Talk(t.Context(), question, send, func(string) {})
	if err != nil || got.Text != "You spent $5." || !got.Counted || got.In != 7 || got.Out != 3 || len(got.Calls) != 1 || got.Calls[0].Tool != "add_task" || string(got.Calls[0].Input) != `{"title":"Look"}` {
		t.Errorf("%+v, %v", got, err)
	}
	roles := []string{}
	for _, message := range said {
		roles = append(roles, string(message.Role)+":"+message.Content)
	}
	if !slices.Equal(roles, []string{"system:Be brief.", `user:{"today":"2026-03-18"}`, "user:Hello", "assistant:Hi"}) || len(offered) != 1 || offered[0].Function.Name != "add_task" {
		t.Errorf("%q with %+v", roles, offered)
	}
}

func TestTalkThatFails(t *testing.T) {
	for cause, want := range map[ai.Cause]error{
		ai.CauseKey:        assistant.ErrKey,
		ai.CauseNotReached: assistant.ErrOffline,
		ai.CauseBusy:       assistant.ErrDeclined,
		ai.CauseNoCredit:   assistant.ErrDeclined,
		ai.CauseModel:      assistant.ErrDeclined,
		ai.CauseRejected:   assistant.ErrDeclined,
	} {
		fails := func(begun bool) Sender {
			return func(_ []ai.Message, _ []ai.Tool, piece func(string), _ func(ai.Message, ai.Usage), failed func(ai.Failure)) func() {
				if begun {
					piece("You")
				}
				failed(ai.Failure{Cause: cause, Message: "The model is not for you."})
				return func() {}
			}
		}
		if _, err := Talk(t.Context(), question, fails(false), func(string) {}); !errors.Is(err, want) {
			t.Errorf("cause %d: %v", cause, err)
		}
		// What began to answer was reached, and is not free.
		got, err := Talk(t.Context(), question, fails(true), func(string) {})
		if err == nil || errors.Is(err, want) || got.Text != "You" {
			t.Errorf("cause %d after a word: %+v, %v", cause, got, err)
		}
	}
	// Whether something was sent does not depend on what came in, and neither do words of the service
	// decide anything.
	for cause, want := range map[ai.Cause]error{ai.CauseOff: assistant.ErrNotSent, ai.CauseNotSent: assistant.ErrNotSent, ai.CauseStopped: assistant.ErrStopped, ai.CauseOther: nil, ai.CauseGaveUp: nil} {
		for _, words := range []string{"Your API key is wrong. Couldn't reach it.", ""} {
			send := func(_ []ai.Message, _ []ai.Tool, _ func(string), _ func(ai.Message, ai.Usage), failed func(ai.Failure)) func() {
				failed(ai.Failure{Cause: cause, Message: words})
				return func() {}
			}
			got, err := Talk(t.Context(), question, send, nil)
			if err == nil || want != nil && !errors.Is(err, want) || want == nil && (errors.Is(err, assistant.ErrKey) || errors.Is(err, assistant.ErrOffline) || errors.Is(err, assistant.ErrDeclined)) {
				t.Errorf("cause %d, %q: %+v, %v", cause, words, got, err)
			}
		}
	}
}

func TestTalkIsStopped(t *testing.T) {
	ctx, stop := context.WithCancel(t.Context())
	stopped := false
	send := func(_ []ai.Message, _ []ai.Tool, piece func(string), _ func(ai.Message, ai.Usage), _ func(ai.Failure)) func() {
		piece("Be")
		return func() { stopped = true }
	}
	got, err := Talk(ctx, question, send, func(string) { stop() })
	if !errors.Is(err, context.Canceled) || got.Text != "Be" || !stopped {
		t.Errorf("%+v, %v, stopped: %v", got, err, stopped)
	}
	never := func([]ai.Message, []ai.Tool, func(string), func(ai.Message, ai.Usage), func(ai.Failure)) func() {
		t.Error("something was sent")
		return func() {}
	}
	if _, err := Talk(ctx, question, never, nil); !errors.Is(err, context.Canceled) {
		t.Error(err)
	}
}

func TestPriceOf(t *testing.T) {
	listed, ok := ai.PriceOf(ai.DefaultModelID)
	price, err := PriceOf(ai.DefaultModelID)
	if !ok || err != nil || price == nil || price.In < int64(listed.Input*1000) || price.Out <= price.In {
		t.Errorf("%+v, %v from %+v", price, err, listed)
	}
	if price, err := PriceOf("my-own-model"); price != nil || err != nil {
		t.Errorf("%+v, %v", price, err)
	}
}
