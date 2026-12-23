// SPDX-License-Identifier: MIT

//go:build js && wasm

package uistate

import (
	"cmp"
	"context"
	"errors"

	"github.com/monstercameron/CashFlux/internal/ai"
	"github.com/monstercameron/CashFlux/internal/aiprovider"
	"github.com/monstercameron/CashFlux/internal/aiservice"
	"github.com/monstercameron/CashFlux/internal/appstate"
	"github.com/monstercameron/CashFlux/internal/kernel/assistant"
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
	price, err := aiservice.PriceOf(out.Model)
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
	case !aiprovider.Near(out.Address) && onlineReady && !onlineAtom.Get():
		out.State = assistant.Offline
	case !out.ByServer && (AIKeyWaits(saved.OpenAIKey) || a.refused == saved.OpenAIKey):
		out.State = assistant.KeyRefused
	}
	return out, nil
}

func (a *asker) Ask(ctx context.Context, request assistant.Request, words func(soFar string)) (assistant.Reply, error) {
	if now, err := a.Connection(ctx); err != nil || now.Address != request.To {
		return assistant.Reply{}, cmp.Or(err, assistant.ErrNotSent)
	}
	key := a.app.Settings().OpenAIKey
	reply, err := aiservice.Talk(ctx, request, a.sender(request, key), words)
	switch {
	case err == nil:
		a.refused = ""
	case errors.Is(err, assistant.ErrKey):
		a.refused = key
	}
	return reply, err
}

// sender sends through the household's server when that is how AI is set up, and else to the address in
// Settings.
func (a *asker) sender(request assistant.Request, key string) aiservice.Sender {
	return func(messages []ai.Message, tools []ai.Tool, piece func(string), done func(ai.Message, ai.Usage), failed func(ai.Failure)) func() {
		pr, effort := CurrentPrefs().Normalize(), a.app.Settings().OpenAIReasoningEffort
		if BackendAIActive(pr) {
			return ai.SendProxyAnswerStreaming(pr.ServerURL, EffectiveServerToken(pr.ServerToken), request.Model, messages, 0, effort, tools, piece, done, failed)
		}
		return ai.SendAnswerStreaming(key, request.Model, messages, 0, effort, tools, request.Longest, piece, done, failed)
	}
}
