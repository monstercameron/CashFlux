// SPDX-License-Identifier: MIT

//go:build js && wasm

package aiservice

import (
	"syscall/js"

	"github.com/monstercameron/CashFlux/internal/ai"
	"github.com/monstercameron/CashFlux/internal/aiprovider"
)

// New returns the service in the browser. It sends nothing until Follow was called.
func New() *Service {
	return &Service{send: sending{
		models: ai.TryKey,
		search: ai.Search,
		answer: func(agreed aiprovider.Service, key, model string, longest int) Sender {
			return func(messages []ai.Message, tools []ai.Tool, piece func(string), done func(ai.Message, ai.Usage), failed func(ai.Failure)) func() {
				return ai.SendAnswerStreaming(agreed, key, model, messages, 0, "", tools, longest, piece, done, failed)
			}
		},
		online: func() bool {
			state := js.Global().Get("navigator").Get("onLine")
			return state.IsUndefined() || state.Truthy()
		},
	}}
}
