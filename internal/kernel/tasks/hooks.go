// SPDX-License-Identifier: MIT

package tasks

import (
	"cmp"
	"fmt"
	"slices"
	"strings"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/figures"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernelread"
	"github.com/monstercameron/CashFlux/internal/taskresolve"
	"github.com/monstercameron/CashFlux/internal/txncontext"
	"github.com/monstercameron/CashFlux/internal/workflow"
)

// Reactions returns the follow-up work tasks do when other records change.
func Reactions() []kernel.Hook {
	return []kernel.Hook{
		{
			Name: "tasks.unlink",
			Tables: []string{
				kernel.Accounts.Table(), kernel.Budgets.Table(), kernel.Goals.Table(),
				kernel.Transactions.Table(), kernel.Members.Table(),
			},
			Run: unlink,
		},
		{
			Name: "tasks.resolve",
			Tables: []string{
				kernel.Transactions.Table(), kernel.TxnLinks.Table(), kernel.Budgets.Table(),
				kernel.Accounts.Table(), kernel.Recurring.Table(), kernel.Goals.Table(),
			},
			Run: resolve,
		},
	}
}

// Invariants returns the rules every change to tasks has to keep.
func Invariants() []kernel.Hook {
	return []kernel.Hook{kernel.Keep("tasks.tree", []string{kernel.Tasks.Table()}, tree)}
}

// unlink frees tasks from records and members that are being deleted. The tasks stay.
func unlink(tx *kernel.Tx) error {
	gone := make(map[Link]bool)
	for kind, collect := range map[LinkKind]func() error{
		ToAccount:     func() error { return deleted(tx, kernel.Accounts, ToAccount, gone) },
		ToBudget:      func() error { return deleted(tx, kernel.Budgets, ToBudget, gone) },
		ToGoal:        func() error { return deleted(tx, kernel.Goals, ToGoal, gone) },
		ToTransaction: func() error { return deleted(tx, kernel.Transactions, ToTransaction, gone) },
		toMember:      func() error { return deleted(tx, kernel.Members, toMember, gone) },
	} {
		if err := collect(); err != nil {
			return fmt.Errorf("find deleted %s records: %w", kind, err)
		}
	}
	return Forget(tx, gone)
}

// Forget frees tasks from records and members that are gone. The tasks stay.
func Forget(tx *kernel.Tx, gone map[Link]bool) error {
	if len(gone) == 0 {
		return nil
	}
	tasks, err := kernel.List(tx, kernel.Tasks)
	if err != nil {
		return err
	}
	for _, task := range tasks {
		linked, assigned := gone[Link{Kind: task.RelatedType, ID: task.RelatedID}], gone[Link{Kind: toMember, ID: task.MemberID}]
		if !linked && !assigned {
			continue
		}
		if linked {
			task.RelatedType, task.RelatedID = Unlinked, ""
		}
		if assigned {
			task.MemberID = ""
		}
		if err := kernel.Put(tx, kernel.Tasks, task); err != nil {
			return err
		}
	}
	return nil
}

// toMember stands for a task's assignee among the links that unlink looks for.
const toMember LinkKind = "member"

func deleted[T any](tx *kernel.Tx, c kernel.Collection[T], kind LinkKind, gone map[Link]bool) error {
	deltas, err := kernel.Deltas(tx, c)
	for _, delta := range deltas {
		if delta.After == nil {
			gone[Link{Kind: kind, ID: delta.ID}] = true
		}
	}
	return err
}

// resolve completes the open tasks whose reason has gone away: a refund arrived, a budget is
// back under its limit, the review queue is empty.
func resolve(tx *kernel.Tx) error {
	tasks, err := kernel.List(tx, kernel.Tasks)
	if err != nil {
		return err
	}
	now := happened{tx: tx}
	for _, task := range tasks {
		if task.Status != domain.StatusOpen || task.Resolve == nil || task.Resolve.IsEmpty() {
			continue
		}
		over, err := now.settles(*task.Resolve)
		if err != nil {
			return err
		}
		if !over {
			continue
		}
		if _, _, err := complete(tx, &task); err != nil {
			return err
		}
		if err := kernel.Put(tx, kernel.Tasks, task); err != nil {
			return err
		}
		tx.Notify(NoticeDoneForYou, task.Title)
	}
	return nil
}

// happened is what the command has done so far. Its parts are worked out when a task first asks.
type happened struct {
	tx    *kernel.Tx
	added []domain.Transaction
	data  *txncontext.Dataset
	calls figures.Calls
	known bool
}

func (h *happened) settles(rule domain.TaskResolve) (bool, error) {
	if !h.known {
		deltas, err := kernel.Deltas(h.tx, kernel.Transactions)
		if err != nil {
			return false, err
		}
		for _, delta := range deltas {
			if delta.Before == nil && delta.After != nil {
				h.added = append(h.added, *delta.After)
			}
		}
		h.known = true
	}
	condition := strings.TrimSpace(rule.Condition)
	rule.Condition = ""
	for _, txn := range h.added {
		event := taskresolve.Event{Txn: &taskresolve.TxnEvent{
			Payee: cmp.Or(txn.Payee, txn.Desc), AmountMinor: txn.Amount.Amount, Currency: txn.Amount.Currency}}
		if ok, err := taskresolve.Resolves(rule, event); err != nil || ok {
			return ok, err
		}
	}
	if condition == "" {
		return false, nil
	}
	return h.holds(condition)
}

// holds evaluates a condition. One that looks at a transaction is only asked about new ones. One
// that cannot be evaluated does not hold: a broken rule must never close a task.
func (h *happened) holds(condition string) (bool, error) {
	aboutTransaction := strings.Contains(condition, txncontext.Prefix)
	if aboutTransaction && len(h.added) == 0 {
		return false, nil
	}
	if h.data == nil {
		data, err := kernelread.Conditions(h.tx, h.tx.Now())
		if err != nil {
			return false, err
		}
		if h.calls, err = kernelread.Calls(h.tx); err != nil {
			return false, err
		}
		h.data = &data
	}
	condition = h.calls.Shown(condition)
	if !aboutTransaction {
		ok, err := workflow.Eval(condition, workflow.Context{Vars: h.data.Vars})
		return ok && err == nil, nil
	}
	for _, txn := range h.added {
		if ok, err := workflow.Eval(condition, txncontext.New(txn, *h.data)); ok && err == nil {
			return true, nil
		}
	}
	return false, nil
}

// What would be wrong with the to-dos after a change, with the title of the to-do.
const (
	RuleCircle = "tasks.rule.circle" // it would be a step of itself, by way of the one whose title comes second
	RuleStep   = "tasks.rule.step"   // it is a step, and what it is a step of would be gone
)

// tree finds steps without their task and tasks that stand below themselves.
func tree(r kernel.Reader, touched kernel.Touched) ([]kernel.Breach, error) {
	all, err := kernel.List(r, kernel.Tasks)
	if err != nil {
		return nil, err
	}
	byID := make(map[string]domain.Task, len(all))
	for _, task := range all {
		byID[task.ID] = task
	}
	above := func(id string) string { return byID[id].ParentID }
	ids := touched.IDs(kernel.Tasks.Table())
	var out []kernel.Breach
	for _, task := range all {
		own := slices.Contains(ids, task.ID)
		if task.ParentID == "" || !own && !slices.Contains(ids, task.ParentID) {
			continue
		}
		parent, there := byID[task.ParentID]
		if !there {
			out = append(out, breach(RuleStep, []string{task.ID, task.ParentID}, task.Title))
		} else if ring := kernel.Ring(task.ID, above); ring != nil {
			out = append(out, breach(RuleCircle, ring, task.Title, parent.Title))
		}
	}
	return out, nil
}

func breach(code string, ids []string, titles ...any) kernel.Breach {
	out := kernel.Breach{Problem: kernel.Problem{Field: "parent", Code: code, Args: titles}}
	for _, id := range ids {
		out.Records = append(out.Records, kernel.RefOf(kernel.Tasks, id))
	}
	return out
}

// ForgetParents puts the steps of tasks that are gone on their own. Sync uses it when the other device added
// a step to a task that this one deleted.
func ForgetParents(tx *kernel.Tx, gone map[string]bool) error {
	all, err := kernel.List(tx, kernel.Tasks)
	if err != nil {
		return err
	}
	for _, task := range all {
		if task.ParentID == "" || !gone[task.ParentID] {
			continue
		}
		task.ParentID = ""
		if err := kernel.Put(tx, kernel.Tasks, task); err != nil {
			return err
		}
	}
	return nil
}
