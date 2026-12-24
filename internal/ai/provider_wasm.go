// SPDX-License-Identifier: MIT

//go:build js && wasm

package ai

import "github.com/monstercameron/CashFlux/internal/aiprovider"

// RealProvider wraps the production browser-fetch transport so it satisfies the
// Provider interface. Boot code constructs one of these when the mock flag is
// off; the mock path constructs a MockProvider instead.
type RealProvider struct {
	// Agreed is the service that somebody agreed to for these requests.
	Agreed aiprovider.Service
}

func (p RealProvider) Chat(apiKey, model string, messages []Message, temperature float64, onResult func(string, Usage), onError func(string)) func() {
	return SendChat(p.Agreed, apiKey, model, messages, temperature, onResult, onError)
}

func (p RealProvider) VisionChat(apiKey, model, systemPrompt, userText, imageURL string, temperature float64, onResult func(string, Usage), onError func(string)) func() {
	return SendVisionChat(p.Agreed, apiKey, model, systemPrompt, userText, imageURL, temperature, onResult, onError)
}

func (p RealProvider) StructuredVisionChat(apiKey, model, systemPrompt, userText, imageURL string, temperature float64, schemaName string, schema []byte, onResult func(string, Usage), onError func(string)) func() {
	return SendStructuredVisionChat(p.Agreed, apiKey, model, systemPrompt, userText, imageURL, temperature, schemaName, schema, onResult, onError)
}
