// SPDX-License-Identifier: MIT

package assistant

import (
	"context"

	"github.com/monstercameron/CashFlux/internal/kernel/assistant"
)

// Answer answers like Ask and keeps nothing.
func (e *example) Answer(_ context.Context, text string) ([]assistant.Fact, error) {
	return exampleAnswer(assistant.Question{Text: text}), nil
}
