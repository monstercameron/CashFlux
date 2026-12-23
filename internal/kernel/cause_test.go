// SPDX-License-Identifier: MIT

package kernel_test

import (
	"testing"

	"github.com/monstercameron/CashFlux/internal/kernel"
)

func TestCauseOf(t *testing.T) {
	if cause, ok := kernel.CauseOf(t.Context()); ok || cause != (kernel.Cause{}) {
		t.Errorf("a person: %+v", cause)
	}
	want := kernel.Cause{Kind: kernel.CauseAssistant, ID: "proposal"}
	if cause, ok := kernel.CauseOf(kernel.Through(t.Context(), want)); !ok || cause != want {
		t.Errorf("the assistant: %+v", cause)
	}
}
