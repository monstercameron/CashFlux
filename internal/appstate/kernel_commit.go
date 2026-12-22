// SPDX-License-Identifier: MIT

package appstate

import (
	"encoding/json"
	"errors"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/store"
	"github.com/monstercameron/CashFlux/internal/workflow"
)

// AfterKernelCommit brings the parts of the App that still live outside internal/kernel up to date
// with records the kernel has just written: transaction observers and the work a newly
// added transaction starts.
//
// Each follow-up moves into a kernel reaction with the area it belongs to, where it commits
// together with the transaction. Remove it here in the same change.
func (a *App) AfterKernelCommit(changes []store.RecordChange) error {
	if err := a.ready(); err != nil {
		return err
	}
	written, err := a.store.ChangeCursor()
	if err != nil {
		return err
	}
	defer a.markFollowUps(written)
	var failures []error
	var added []domain.Transaction
	transactions := false
	for _, change := range changes {
		switch change.Table {
		case "transactions":
			transactions = true
			if change.Before != nil || change.After == nil {
				continue
			}
			var txn domain.Transaction
			if err := json.Unmarshal(change.After, &txn); err != nil {
				failures = append(failures, err)
				continue
			}
			// Nothing follows from a balance correction, or from the household moving its own money.
			if !txn.IsBalanceCheckpoint() && !txn.IsTransfer() {
				added = append(added, txn)
			}
		}
	}
	overspent, err := a.budgetsNewlyOver(changes)
	failures = append(failures, err)
	if overspent {
		defer a.RunTriggered(workflow.TriggerBudgetExceeded, nil)
	}
	reached, err := a.goalsNewlyReached(changes)
	failures = append(failures, err)
	if reached {
		defer a.RunTriggered(workflow.TriggerGoalReached, nil)
	}
	if !transactions {
		return errors.Join(failures...)
	}
	a.fireTxnMutated()
	if len(added) == 0 || a.triggersSuspended {
		return errors.Join(failures...)
	}
	if len(added) == 1 {
		a.RunTriggered(workflow.TriggerTxnAdded, &added[0])
	} else {
		a.RunTriggered(workflow.TriggerTxnAdded, nil)
	}
	return errors.Join(failures...)
}

// AfterReversal does the same after an undo or a put back. The records are as they were, so no workflow
// starts: what it did the first time is undone or put back by itself.
func (a *App) AfterReversal() error {
	if err := a.ready(); err != nil {
		return err
	}
	written, err := a.store.ChangeCursor()
	if err != nil {
		return err
	}
	defer a.markFollowUps(written)
	a.fireTxnMutated()
	return nil
}

// markFollowUps notes that what was written after the given place followed from the kernel's commit.
func (a *App) markFollowUps(written uint64) {
	a.logErr("mark what follows from a command, which now counts as a change by the person", a.store.MarkFollowUps(written))
}
