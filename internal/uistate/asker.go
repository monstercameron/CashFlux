// SPDX-License-Identifier: MIT

//go:build js && wasm

package uistate

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"time"

	"github.com/monstercameron/CashFlux/internal/ai"
	"github.com/monstercameron/CashFlux/internal/aiprovider"
	"github.com/monstercameron/CashFlux/internal/appstate"
	"github.com/monstercameron/CashFlux/internal/kernel/assistant"
	"github.com/monstercameron/CashFlux/internal/kernel/documents"
	"github.com/monstercameron/CashFlux/internal/money"
)

// asker sends the assistant's requests to the AI service that is set up on this device. The kernel calls
// it only with what a person agreed to. The key stays here.
type asker struct {
	app *appstate.App
	// refused is the key that the service did not accept at the last attempt.
	refused string
}

var _ assistant.Asker = (*asker)(nil)

func (a *asker) model() string { return cmp.Or(a.app.Settings().OpenAIModel, ai.DefaultModelID) }

func (a *asker) Connection(context.Context) (assistant.Connection, error) {
	pr, saved := CurrentPrefs().Normalize(), a.app.Settings()
	out := assistant.Connection{State: assistant.Ready, Model: a.model()}
	price, err := priceOf(out.Model)
	if err != nil {
		return out, err
	}
	out.Price = price
	if BackendAIActive(pr) {
		out.Name, out.Address, out.ByServer = pr.ServerURL, pr.ServerURL, true
	} else if address, err := aiprovider.Address(saved.OpenAIBaseURL); err == nil && saved.OpenAIKey != "" {
		out.Name, out.Address = AIServiceName(), address
	}
	switch {
	case AIDisabled(pr):
		out.State = assistant.Off
	case out.Name == "":
		out.State = assistant.NoService
	case onlineReady && !onlineAtom.Get():
		out.State = assistant.Offline
	case !out.ByServer && (AIKeyWaits(saved.OpenAIKey) || a.refused == saved.OpenAIKey):
		out.State = assistant.KeyRefused
	}
	return out, nil
}

// priceOf returns what a token of a model costs. The list has dollars for a million of them, so a
// dollar there is a thousand billionths for one.
func priceOf(model string) (*assistant.Price, error) {
	listed, ok := ai.PriceOf(model)
	if !ok {
		return nil, nil
	}
	in, err := money.RateOf(listed.Input)
	if err != nil {
		return nil, err
	}
	out, err := money.RateOf(listed.Output)
	if err != nil {
		return nil, err
	}
	var price assistant.Price
	if price.In, err = in.Of(1000, money.RoundCeiling); err != nil {
		return nil, err
	}
	price.Out, err = out.Of(1000, money.RoundCeiling)
	return &price, err
}

func (a *asker) Ask(ctx context.Context, request assistant.Request, words func(soFar string)) (assistant.Reply, error) {
	type end struct {
		reply assistant.Reply
		err   error
	}
	ends, news := make(chan end, 1), make(chan struct{}, 1)
	var text soFar
	done := func(message ai.Message, usage ai.Usage) {
		reply := assistant.Reply{Text: message.Content, Counted: usage.TotalTokens > 0, In: int64(usage.PromptTokens), Out: int64(usage.CompletionTokens)}
		for _, call := range message.ToolCalls {
			reply.Calls = append(reply.Calls, assistant.Call{Tool: call.Function.Name, Input: json.RawMessage(call.Function.Arguments)})
		}
		ends <- end{reply: reply}
	}
	failed := func(message string) { ends <- end{err: sendingError(message)} }
	key := a.app.Settings().OpenAIKey
	cancel := a.send(request, key, func(piece string) {
		text.add(piece)
		select {
		case news <- struct{}{}:
		default: // the page has not looked at the last piece yet, and sees both at once
		}
	}, done, failed)
	late := time.NewTimer(answerWithin)
	defer late.Stop()
	for {
		select {
		case <-news:
			words(text.String())
		case got := <-ends:
			if got.err == nil {
				a.refused = ""
				return got.reply, nil
			}
			return assistant.Reply{Text: text.String()}, a.sorted(got.err, key, text.String() != "")
		case <-ctx.Done():
			cancel()
			return assistant.Reply{Text: text.String()}, ctx.Err()
		case <-late.C:
			cancel()
			return assistant.Reply{Text: text.String()}, errors.New("the AI service took too long")
		}
	}
}

// soFar is an answer that is still coming in.
type soFar struct {
	mu   sync.Mutex
	text strings.Builder
}

func (s *soFar) add(piece string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.text.WriteString(piece)
}

func (s *soFar) String() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.text.String()
}

// sorted names the reasons a person can do something about. A service that has begun to answer was
// reached, whatever ended the answer.
func (a *asker) sorted(err error, key string, begun bool) error {
	switch {
	case begun:
		return err
	case errors.Is(err, documents.ErrKey):
		a.refused = key
		return assistant.ErrKey
	case errors.Is(err, documents.ErrOffline):
		return assistant.ErrOffline
	}
	return err
}

func (a *asker) send(request assistant.Request, key string, piece func(string), done func(ai.Message, ai.Usage), failed func(string)) func() {
	messages := []ai.Message{{Role: ai.RoleSystem, Content: request.Rules}, {Role: ai.RoleUser, Content: request.Data}}
	for _, turn := range request.Turns {
		role := ai.RoleAssistant
		if turn.By == assistant.ByPerson {
			role = ai.RoleUser
		}
		messages = append(messages, ai.Message{Role: role, Content: turn.Text})
	}
	var tools []ai.Tool
	for _, tool := range request.Tools {
		tools = append(tools, ai.FunctionTool(tool.Name, tool.Says, tool.Input))
	}
	pr, effort := CurrentPrefs().Normalize(), a.app.Settings().OpenAIReasoningEffort
	if BackendAIActive(pr) {
		return ai.SendProxyChatToolsStreaming(pr.ServerURL, EffectiveServerToken(pr.ServerToken), request.Model, messages, 0, effort, tools, piece, done, failed)
	}
	return ai.SendAnswerStreaming(key, request.Model, messages, 0, effort, tools, request.Longest, piece, done, failed)
}
