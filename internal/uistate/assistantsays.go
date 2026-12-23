// SPDX-License-Identifier: MIT

//go:build js && wasm

package uistate

import (
	"time"

	"github.com/monstercameron/CashFlux/internal/assistantwords"
	"github.com/monstercameron/CashFlux/internal/kernel/assistant"
)

// AssistantSays writes an answer of the assistant as one text. today is the household's day.
func AssistantSays(facts []assistant.Fact, today time.Time) string {
	return assistantwords.All(facts, today, T)
}
