// SPDX-License-Identifier: MIT

package apphost

import (
	"testing"

	"github.com/monstercameron/CashFlux/internal/kernel/assistant"
	"github.com/monstercameron/CashFlux/internal/kernel/setup"
	"github.com/monstercameron/CashFlux/internal/kernelread/aidesk"
)

// Setup takes the proposals away with the example, and does not load the example beside a conversation.
func TestSetupLeavesNoProposal(t *testing.T) {
	t.Parallel()
	calls := []aidesk.Call{toolCall("add_task", `{"title":"Call the bank"}`)}
	t.Run("start with your own", func(t *testing.T) {
		app, h := assistedHost(t, false, &aiService{state: assistant.Ready, calls: calls})
		if _, err := h.Setup.LoadSample(t.Context()); err != nil {
			t.Fatal(err)
		}
		got := proposed(t, h, "q")
		page, err := h.Setup.Page(t.Context(), setup.View{})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := h.Setup.StartOwn(t.Context(), page.Own.Mark); err != nil {
			t.Fatal(err)
		}
		if isKept(app, got.ID) {
			t.Error("the proposal is still there")
		}
	})
	t.Run("load the example", func(t *testing.T) {
		app, h := assistedHost(t, false, &aiService{state: assistant.Ready, calls: calls})
		got := proposed(t, h, "q")
		if _, err := h.Setup.LoadSample(t.Context()); err == nil {
			t.Fatal("the example was loaded beside a conversation")
		}
		if _, err := h.Assistant.Remove(t.Context(), "q-c"); err != nil {
			t.Fatal(err)
		}
		if _, err := h.Setup.LoadSample(t.Context()); err != nil {
			t.Fatal(err)
		}
		if isKept(app, got.ID) {
			t.Error("the proposal is still there")
		}
	})
}
