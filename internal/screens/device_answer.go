// SPDX-License-Identifier: MIT

//go:build js && wasm

package screens

import (
	"context"
	"slices"

	"github.com/monstercameron/CashFlux/internal/kernel/assistant"
	"github.com/monstercameron/CashFlux/internal/uistate"
)

// deviceAnswer answers a question on the device, and says in which kind of bubble. It sends nothing.
// answered is false when the device has no answer, so that a service would have to be asked.
func deviceAnswer(question string) (role, text string, answered bool) {
	host, err := uistate.Kernel()
	if err != nil {
		return "assistant", uistate.KernelProblem(err), true
	}
	says, err := host.Assistant.Answer(context.Background(), question)
	if err != nil {
		return "assistant", uistate.KernelProblem(err), true
	}
	if says[0].Kind == assistant.CannotSay {
		return "", "", false
	}
	role = "assistant"
	if slices.Contains([]assistant.FactKind{assistant.SayAfford, assistant.SayNotAfford}, says[0].Kind) {
		role = "afford"
	}
	return role, uistate.AssistantSays(says, host.Kernel.Today()), true
}
