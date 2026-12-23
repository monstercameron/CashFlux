// SPDX-License-Identifier: MIT

package uistate

import (
	"errors"

	"github.com/monstercameron/CashFlux/internal/ai"
	"github.com/monstercameron/CashFlux/internal/aiprovider"
	"github.com/monstercameron/CashFlux/internal/kernel/documents"
)

// sendingError sorts the failures of the service by what a person can do about them.
func sendingError(failure ai.Failure) error {
	switch failure.Cause {
	case ai.CauseKey:
		return documents.ErrKey
	case ai.CauseNotReached:
		return documents.ErrOffline
	case ai.CauseBusy:
		return documents.ErrBusy
	case ai.CauseNoCredit:
		return documents.ErrCredit
	case ai.CauseOff, ai.CauseNotSent, ai.CauseStopped, ai.CauseModel:
		return documents.ErrSettings
	}
	return errors.New(failure.Message)
}

// reachable reports whether a request can get to an address. One in the home network needs no internet.
func reachable(online bool, address string) bool { return online || aiprovider.Near(address) }
