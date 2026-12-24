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
		server: js.Global().Get("location").Get("origin").String(),
		models: ai.TryKey,
		search: ai.Search,
		answer: func(agreed aiprovider.Service, key, model string, longest int) Sender {
			return func(messages []ai.Message, tools []ai.Tool, piece func(string), done func(ai.Message, ai.Usage), failed func(ai.Failure)) func() {
				return ai.SendAnswerStreaming(agreed, key, model, messages, 0, "", tools, longest, piece, done, failed)
			}
		},
		file: AskFile,
		online: func() bool {
			state := js.Global().Get("navigator").Get("onLine")
			return state.IsUndefined() || state.Truthy()
		},
	}}
}

// AskFile sends a request about a file, once.
func AskFile(a Asked, done func(string, ai.Usage), failed func(ai.Failure)) (cancel func()) {
	switch {
	case a.Picture != "":
		return ai.AskAboutPicture(a.Agreed, a.Key, a.Model, a.Instruction, a.Text, a.Picture, a.Options, a.SchemaName, a.Schema, done, failed)
	case a.File != "":
		return ai.AskAboutFile(a.Agreed, a.Key, a.Model, a.Instruction, a.Text, a.Name, a.File, a.Options, a.SchemaName, a.Schema, done, failed)
	}
	messages := []ai.Message{{Role: ai.RoleSystem, Content: a.Instruction}, {Role: ai.RoleUser, Content: a.Text}}
	return ai.AskStructured(a.Agreed, a.Key, a.Model, messages, a.Options, a.SchemaName, a.Schema, done, failed)
}
