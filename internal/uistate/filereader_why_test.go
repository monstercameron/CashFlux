// SPDX-License-Identifier: MIT

package uistate

import (
	"testing"

	"github.com/monstercameron/CashFlux/internal/ai"
	"github.com/monstercameron/CashFlux/internal/kernel/documents"
)

func TestSendingErrorGoesByTheCause(t *testing.T) { // #732
	for cause, want := range map[ai.Cause]error{
		ai.CauseKey: documents.ErrKey, ai.CauseNotReached: documents.ErrOffline, ai.CauseBusy: documents.ErrBusy, ai.CauseNoCredit: documents.ErrCredit,
		ai.CauseOff: documents.ErrSettings, ai.CauseNotSent: documents.ErrSettings, ai.CauseStopped: documents.ErrSettings, ai.CauseModel: documents.ErrSettings,
	} {
		// The service writes part of some messages, so the words decide nothing.
		if got := sendingError(ai.Failure{Cause: cause, Message: "your key may not have access, quota, rate-limiting"}); got != want {
			t.Errorf("cause %d: got %v, want %v", cause, got, want)
		}
	}
	if got := sendingError(ai.Failure{Message: "Something about your API key"}); got == nil || got.Error() != "Something about your API key" {
		t.Errorf("got %v", got)
	}
}

func TestReachable(t *testing.T) { // #732
	for address, want := range map[string]bool{
		"http://localhost:11434/v1": true, "http://192.168.1.20:8080": true, "https://api.openai.com/v1": false, "": false,
	} {
		if got := reachable(false, address); got != want {
			t.Errorf("%q without the internet: got %v", address, got)
		}
		if !reachable(true, address) {
			t.Errorf("%q with the internet cannot be reached", address)
		}
	}
}
