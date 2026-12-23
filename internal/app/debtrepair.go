// SPDX-License-Identifier: MIT

//go:build js && wasm

package app

import (
	"context"
	"errors"
	"log/slog"
	"strings"
	"time"

	"github.com/monstercameron/CashFlux/internal/appstate"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/accounts"
	"github.com/monstercameron/CashFlux/internal/syncstate"
	"github.com/monstercameron/CashFlux/internal/uistate"
)

// debtRepair keeps one conversion at a time. failed is set when one did not work out: it is tried again
// when the app is opened the next time, and not with a new copy after every change. round is the first
// sync since the app was opened, and again looks at the debts once more while they wait for it.
var debtRepair = struct {
	running, failed bool
	round           syncstate.FirstRound
	again           *time.Timer
}{round: syncstate.FirstRound{Patience: 30 * time.Second}}

func init() { uistate.DebtsUnsynced = debtsUnsynced }

// repairDebts gives debts that stored what is owed as a positive number the sign every other account
// has (#530). It runs when the household has been opened, and when records came in from elsewhere. A
// full copy of the household is stored first. Debts that need an answer wait for a person.
//
// With sync on it waits for the first round. The other side of a payment may still be on another
// device, and without it the payment looks like a purchase. When no round succeeds in time, only debts
// without such an entry are converted. The others wait for one that does, or for a person.
//
// Somebody who restores that copy gets their data as it was, and the debts are corrected again right
// away: the rest of the app only counts right with the one sign.
func repairDebts() {
	app := appstate.Default
	host, err := uistate.Kernel()
	if err != nil || app == nil || debtRepair.running || debtRepair.failed {
		return
	}
	unsynced := debtsUnsynced()
	found, err := host.Accounts.DebtRepairs(context.Background(), accounts.DebtQuery{Scope: accounts.OpenDebts, Unsynced: unsynced})
	if err != nil {
		slog.Error("debts could not be checked", "err", err)
		return
	}
	var ready []accounts.DebtRepairRow
	original := uistate.Original{Label: uistate.T("accounts.debtLateCopy"), Repair: "late-debt-entries", Latest: true}
	for _, row := range found.Rows {
		if row.State != accounts.DebtReady {
			continue
		}
		ready = append(ready, row)
		if row.On.IsZero() {
			original = uistate.Original{Label: uistate.T("accounts.debtRepairCopy"), Repair: "debts"}
		}
	}
	if len(ready) == 0 || !found.CanEdit || debtsWaitForSync() {
		return
	}
	debtRepair.running = true
	uistate.SaveOriginalThen(original, func(copyID string, err error) {
		defer func() { debtRepair.running = false }()
		switch {
		case errors.Is(err, uistate.ErrCopyOutdated):
			// The change that came in between leads to the next check, which makes a new copy.
		case err != nil:
			slog.Error("no copy, so the debts were not converted", "err", err)
			debtRepair.failed = true
			uistate.PostNotice(uistate.T(accounts.ProblemNoCopy), true)
		default:
			correctDebts(app, host.Accounts, ready, copyID, unsynced)
		}
	})
}

// debtsWaitForSync reports whether the debts have to wait for what other devices have sent. They are
// looked at again when that has come in, and otherwise after a while.
func debtsWaitForSync() bool {
	if !debtsUnsynced() {
		return false
	}
	left := debtRepair.round.Wait(loadSyncStatus().State)
	if left == 0 {
		return false
	}
	lookAtDebtsAgain(left)
	return true
}

// debtsUnsynced reports whether sync is on and has not brought what other devices sent yet.
func debtsUnsynced() bool {
	pr := uistate.LoadPrefs().Normalize()
	if pr.BackendDisabled || strings.TrimSpace(pr.ServerURL) == "" || effectiveServerToken(pr) == "" && signedInUserID() == "" {
		return false
	}
	return !debtRepair.round.Heard()
}

func lookAtDebtsAgain(after time.Duration) {
	if debtRepair.again != nil {
		debtRepair.again.Stop()
	}
	debtRepair.again = time.AfterFunc(after, resumeDebts)
}

func resumeDebts() {
	app := appstate.Default
	if app == nil || debtsWaitForSync() {
		return
	}
	if bootFinancialJobsPaused() {
		lookAtDebtsAgain(time.Second) // records are being loaded or taken over right now
		return
	}
	debtRepair.again = nil
	whenSaved(app, repairDebts)
}

// debtsHearOfSync tells waiting debts how a sync ended. The first one that brought everything also
// settles debts that did not get an answer in time.
func debtsHearOfSync(phase syncstate.SyncPhase) {
	first := phase == syncstate.PhaseSynced && !debtRepair.round.Heard()
	debtRepair.round.Note(phase)
	if first || debtRepair.again != nil && phase != syncstate.PhaseSyncing {
		lookAtDebtsAgain(0) // soon, but not in the middle of the sync
	}
}

// correctDebts converts debts after their copy was stored, and tells the person what changed and what
// did not work out.
func correctDebts(app *appstate.App, api accounts.API, ready []accounts.DebtRepairRow, copyID string, unsynced bool) {
	converted, failed := convertDebts(app, api, ready, copyID, unsynced)
	if len(converted) == 0 {
		uistate.DeleteCheckpoint(copyID)
	}
	if len(failed) > 0 {
		debtRepair.failed = true
	}
	if text := uistate.DebtNotice(converted, failed); text != "" {
		uistate.PostNotice(text, len(failed) > 0)
	}
}

// convertDebts converts one debt after the other and returns those that were, and those that could not
// be. A debt that changed since it was looked at is neither: that change leads to the next check. Each is
// one commit, so that stopping in between leaves every debt either converted or untouched. It is no step
// that Undo takes back: the next check would only convert again.
func convertDebts(app *appstate.App, api accounts.API, ready []accounts.DebtRepairRow, copyID string, unsynced bool) (converted, failed []accounts.DebtRepairRow) {
	if err := applyOthersChanges(app, func() error {
		for _, row := range ready {
			receipt, err := api.RepairDebt(context.Background(), row.AccountID, accounts.DebtRepair{Copy: copyID, Expected: &row.After, Unsynced: unsynced})
			switch {
			case errors.Is(err, kernel.ErrConflict):
			case err != nil:
				slog.Error("a debt was not converted", "account", row.AccountID, "err", err)
				failed = append(failed, row)
			case receipt.Changed():
				converted = append(converted, row)
			}
		}
		return nil
	}); err != nil {
		slog.Error("debts were not converted", "err", err)
	}
	return converted, failed
}
