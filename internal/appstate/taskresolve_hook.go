// SPDX-License-Identifier: MIT

package appstate

import (
	"sync"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/store"
	"github.com/monstercameron/CashFlux/internal/taskresolve"
	"github.com/monstercameron/CashFlux/internal/txncontext"
)

// lastAutoResolve is the single-step session-undo snapshot for the most recent
// auto-resolve pass (the dataset just before it completed tasks) plus the titles
// it closed, so the "Done for you" toast can be undone within the session.
var lastAutoResolve *lastAutoResolveState

type lastAutoResolveState struct {
	app      *App
	changes  []store.RecordChange
	snapshot *store.Dataset
	titles   []string
}

// taskResolveVarsCache reuses the dataset-wide workflow variables across the
// consecutive transaction events emitted by one import batch. Every store
// mutation advances Rev, so the cached view is discarded before a later write
// can observe stale dataset state. App operations run on the wasm thread; the
// mutex also keeps native callers safe when independent apps resolve at once.
var taskResolveVarsCache struct {
	sync.Mutex
	app  *App
	rev  uint64
	vars map[string]float64
}

// resolveTasksForTxn evaluates every open self-resolving task (domain.Task.Resolve)
// against the transaction that just posted and auto-completes the ones whose rule
// is satisfied (XC8). It runs on the store-mutation path (a data event), never on
// a timer. Each auto-completion posts a quiet, undoable "Done for you: …" notice
// via the Notifier seam. A malformed condition is logged and skipped — a broken
// rule never closes a task.
func (a *App) resolveTasksForTxn(t domain.Transaction) {
	if a.triggersSuspended {
		return // don't self-resolve while applying workflow effects
	}
	tasks := a.Tasks()
	if !hasOpenResolveTask(tasks) {
		return
	}
	context := txncontext.New(t, txncontext.Dataset{
		Vars: a.taskResolveVars(), Transactions: a.Transactions(),
		Accounts: a.Accounts(), Categories: a.Categories(), CustomFields: a.CustomFieldDefs(),
		TwoDecimals: a.Settings().TwoDecimals,
	})
	ev := taskresolve.Event{
		Vars: context.Vars,
		Strs: context.Strs,
		Txn: &taskresolve.TxnEvent{
			Payee:       txnPayeeOrDesc(t),
			AmountMinor: t.Amount.Amount,
			Currency:    t.Amount.Currency,
		},
	}

	var resolved []domain.Task
	for _, tk := range tasks {
		if tk.Status != domain.StatusOpen || tk.Resolve == nil {
			continue
		}
		ok, err := taskresolve.Resolves(*tk.Resolve, ev)
		if err != nil {
			a.log.Warn("task resolve condition failed", "task", tk.ID, "err", err)
			continue
		}
		if ok {
			resolved = append(resolved, tk)
		}
	}
	if len(resolved) == 0 {
		return
	}
	// Snapshot for single-step undo before mutating.
	if snap, err := a.store.Snapshot(); err == nil {
		st := &lastAutoResolveState{app: a, snapshot: &snap}
		for _, tk := range resolved {
			st.titles = append(st.titles, tk.Title)
		}
		lastAutoResolve = st
	}
	for _, tk := range resolved {
		if err := a.CompleteTask(tk.ID, "", a.clock()); err != nil {
			a.logErr("autoResolveComplete", err)
			continue
		}
		a.log.Info("task auto-resolved", "task", tk.ID)
		if a.Notifier != nil {
			a.Notifier("Done for you: " + tk.Title)
		}
	}
	a.fireTxnMutated()
}

// hasOpenResolveTask reports whether any task can be considered by the hook.
func hasOpenResolveTask(tasks []domain.Task) bool {
	for _, task := range tasks {
		if task.Status == domain.StatusOpen && task.Resolve != nil {
			return true
		}
	}
	return false
}

// taskResolveVars returns the engine variables for the current store revision.
func (a *App) taskResolveVars() map[string]float64 {
	rev := a.store.Rev()
	taskResolveVarsCache.Lock()
	defer taskResolveVarsCache.Unlock()
	if taskResolveVarsCache.app == a && taskResolveVarsCache.rev == rev {
		return taskResolveVarsCache.vars
	}
	vars := a.engineVars()
	taskResolveVarsCache.app = a
	taskResolveVarsCache.rev = rev
	taskResolveVarsCache.vars = vars
	return vars
}

// UndoLastAutoResolve reverts the most recent auto-resolve pass, restoring the
// tasks it closed. It returns the titles that were restored (for a confirmation)
// and whether an undo was available. Single-step: only the latest pass can be
// undone, and it is consumed once used.
func (a *App) UndoLastAutoResolve() ([]string, bool) {
	if lastAutoResolve == nil || lastAutoResolve.app != a || a.roleGuard() != nil {
		return nil, false
	}
	st := lastAutoResolve
	lastAutoResolve = nil
	if len(st.changes) > 0 {
		undo := make([]store.RecordChange, 0, len(st.changes))
		for i := len(st.changes) - 1; i >= 0; i-- {
			change := st.changes[i]
			change.Before, change.After = change.After, change.Before
			undo = append(undo, change)
		}
		if err := a.store.ReplayChangesExpected(undo); err != nil {
			a.logErr("autoResolveUndoChanges", err)
			return nil, false
		}
		a.fireTxnMutated()
		return st.titles, true
	}
	if st.snapshot == nil {
		return nil, false
	}
	if err := a.store.Load(*st.snapshot); err != nil {
		a.logErr("autoResolveUndoLoad", err)
		return nil, false
	}
	a.fireTxnMutated()
	return st.titles, true
}

// txnPayeeOrDesc returns the transaction's payee, falling back to its description.
func txnPayeeOrDesc(t domain.Transaction) string {
	if t.Payee != "" {
		return t.Payee
	}
	return t.Desc
}
