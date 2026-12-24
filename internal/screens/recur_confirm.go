// SPDX-License-Identifier: MIT

//go:build js && wasm

package screens

import (
	"context"

	"github.com/monstercameron/CashFlux/internal/appstate"
	"github.com/monstercameron/CashFlux/internal/kernel"
	recurringkernel "github.com/monstercameron/CashFlux/internal/kernel/recurring"
	"github.com/monstercameron/CashFlux/internal/recurdiscover"
)

// ConfirmRecurCandidate turns a discovered candidate into a tracked recurring
// commitment and back-claims the cycles it was detected from.
//
// It was extracted when SM-6 gave the same action a second home (the per-account
// "repeating charges here" panel). The back-claim is the part that must not be
// duplicated: confirming without linking the evidence transactions leaves the new
// commitment looking like it has never been paid, so the bills surface immediately
// reports every past cycle as missed. Two copies of that would have stayed correct
// for exactly as long as nobody edited one of them.
//
// When all evidence charges share a single non-base currency, the candidate's
// amount is kept directly in that currency so Track does not round-trip it
// through the household currency (#535). Returns whether that worked; a problem
// is shown as a notice.
func ConfirmRecurCandidate(c recurdiscover.Candidate, base string) bool {
	if appstate.Default == nil {
		return false
	}
	amount := appstate.Default.CandidateAmount(c, base)
	return doRecurring(func(ctx context.Context, api recurringkernel.API) error {
		_, err := api.Track(ctx, recurringkernel.Charge{ID: kernel.NewID(), Name: c.Payee, Amount: amount,
			Cadence: recurdiscover.DomainCadence(c.Evidence.Cadence), LastSeen: c.Evidence.LastSeen,
			AccountID: c.AccountID, TransactionIDs: c.Evidence.TxnIDs})
		return err
	})
}
