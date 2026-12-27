// SPDX-License-Identifier: MIT

package appstate

import (
	"slices"

	"github.com/monstercameron/CashFlux/internal/store"
)

// AfterKernelCommit tells the observers of transactions, which still live outside internal/kernel,
// about records the kernel has just written.
func (a *App) AfterKernelCommit(changes []store.RecordChange) error {
	if err := a.ready(); err != nil {
		return err
	}
	if !slices.ContainsFunc(changes, func(change store.RecordChange) bool { return change.Table == "transactions" }) {
		return nil
	}
	return a.AsFollowUp(a.tellTxnObservers)
}

// AfterReversal does the same after an undo or a put back. The records are as they were, so no workflow
// starts: what it did the first time is undone or put back by itself.
func (a *App) AfterReversal() error {
	return a.AsFollowUp(a.tellTxnObservers)
}

// tellTxnObservers calls every registered OnTxnMutated observer without running settleLoans,
// because the kernel already settles loan interest inside each command.
func (a *App) tellTxnObservers() error {
	if a.suppressTxnObservers {
		return nil
	}
	for _, fn := range a.txnMutatedFns {
		fn()
	}
	return nil
}

// AsFollowUp does what follows from a command of the kernel. The undo key then takes it back with that
// command.
func (a *App) AsFollowUp(do func() error) error {
	if err := a.ready(); err != nil {
		return err
	}
	written, err := a.store.ChangeCursor()
	if err != nil {
		return err
	}
	defer a.markFollowUps(written)
	return do()
}

// markFollowUps notes that what was written after the given place followed from the kernel's commit.
func (a *App) markFollowUps(written uint64) {
	a.logErr("mark what follows from a command, which now counts as a change by the person", a.store.MarkFollowUps(written))
}
