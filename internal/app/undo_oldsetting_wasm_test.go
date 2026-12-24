// SPDX-License-Identifier: MIT

//go:build js && wasm

package app

import (
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/appstate"
	"github.com/monstercameron/CashFlux/internal/browserstore"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/store"
	"github.com/monstercameron/CashFlux/internal/uistate"
)

// Settings of an older version lie in the browser store until somebody reads them. Reading one moves it
// into the dataset, which is nothing to undo: Undo takes back the amount and leaves the setting (#708).
// The old copy goes when the dataset is on the disk, and not when saving failed.
func TestUndoLeavesASettingThatWasMoved(t *testing.T) {
	const setting, value = "cashflux:test-old-setting", "cashflux:test-old-value"
	reads := func(t *testing.T) {
		t.Helper()
		if s, v := uistate.SettingKVGet(setting), uistate.KVGet(value); s != "1" || v != "kept" {
			t.Fatalf("the values are %q and %q", s, v)
		}
	}
	old := func() bool {
		s, v := browserstore.GetString(setting), browserstore.GetString(value)
		if (s == "1") != (v == "kept") {
			t.Errorf("only one old copy is there: %q, %q", s, v)
		}
		return s == "1"
	}
	for name, order := range map[string]struct{ readFirst, captured, fails bool }{
		"the amount, then the setting":           {},
		"the setting, then the amount":           {readFirst: true},
		"two saves, the setting in the second":   {captured: true},
		"the amount first and saving fails once": {fails: true},
		"the setting first and saving fails":     {readFirst: true, fails: true},
	} {
		t.Run(name, func(t *testing.T) {
			isolateDurableGlobals(t)
			a, commits := bv6dJournal(t, false)
			browserstore.Set(setting, "1")
			browserstore.Set(value, "kept")
			t.Cleanup(func() {
				browserstore.Remove(setting)
				browserstore.Remove(value)
			})
			save := func(fails bool) {
				t.Helper()
				saved := make(chan error, 1)
				a.RequestDurable(func(r appstate.DurableResult) { saved <- r.Err })
				commit := waitSOLP2Commit(t, commits)
				if fails {
					commit.done(errors.New("the disk is full"))
				} else {
					bv6dFinish(t, commit)
				}
				if err := answerOf(t, saved); (err != nil) != fails {
					t.Fatalf("saving: %v", err)
				}
			}
			budget := a.Budgets()[0]
			start := budget.Limit
			if order.readFirst {
				reads(t)
			}
			budget.Limit = money.New(start.Amount+500, start.Currency)
			if err := a.PutBudgetAt(budget, time.Now()); err != nil {
				t.Fatal(err)
			}
			if order.captured {
				save(false)
			}
			reads(t)
			if !old() {
				t.Fatal("the old copy is gone before the dataset is on the disk")
			}
			if order.fails {
				save(true)
				if !old() {
					t.Fatal("the old copy is gone although saving failed")
				}
			}
			save(false)
			if old() {
				t.Fatal("the old copy is still there after saving")
			}

			undone := make(chan error, 1)
			undoLastChangeThen(false, func(err error) { undone <- err })
			bv6dFinish(t, waitSOLP2Commit(t, commits))
			if err := answerOf(t, undone); err != nil {
				t.Fatal(err)
			}
			if got := a.Budgets()[0].Limit; got != start {
				t.Errorf("after one Undo the limit is %v, want %v", got, start)
			}
			reads(t)
		})
	}
}

// An action that reads an old setting between two of its changes stays one step: one Undo takes back
// both changes, and the setting stays. The move used to split it, and the first change was left (#708).
func TestAnActionThatReadsAnOldSettingIsOneStep(t *testing.T) {
	const setting = "cashflux:test-old-setting"
	isolateDurableGlobals(t)
	a, commits := bv6dJournal(t, false)
	browserstore.Set(setting, "1")
	t.Cleanup(func() { browserstore.Remove(setting) })
	budget := a.Budgets()[0]
	start := budget
	budget.Limit = money.New(start.Limit.Amount+500, start.Limit.Currency)
	if err := a.PutBudgetAt(budget, time.Now()); err != nil {
		t.Fatal(err)
	}
	if got := uistate.SettingKVGet(setting); got != "1" {
		t.Fatalf("the setting is %q", got)
	}
	other := start
	other.ID, other.Name = "test-second-budget", "Second"
	if err := a.PutBudgetAt(other, time.Now()); err != nil {
		t.Fatal(err)
	}
	many := len(a.Budgets())
	saved := make(chan error, 1)
	a.RequestDurable(func(r appstate.DurableResult) { saved <- r.Err })
	bv6dFinish(t, waitSOLP2Commit(t, commits))
	if err := answerOf(t, saved); err != nil {
		t.Fatal(err)
	}

	undone := make(chan error, 1)
	undoLastChangeThen(false, func(err error) { undone <- err })
	bv6dFinish(t, waitSOLP2Commit(t, commits))
	if err := answerOf(t, undone); err != nil {
		t.Fatal(err)
	}
	if got := a.Budgets()[0].Limit; got != start.Limit || len(a.Budgets()) != many-1 {
		t.Errorf("after one Undo the limit is %v, want %v, and there are %d budgets, want %d", got, start.Limit, len(a.Budgets()), many-1)
	}
	if got := uistate.SettingKVGet(setting); got != "1" {
		t.Errorf("after the Undo the setting is %q", got)
	}
}

// When the app closes before the dataset was saved, the next start finds the old copy and moves it
// again: once, and still as nothing to undo.
func TestASettingIsMovedAgainByTheNextStart(t *testing.T) {
	const setting = "cashflux:test-old-setting"
	isolateDurableGlobals(t)
	bv6dJournal(t, false)
	browserstore.Set(setting, "1")
	t.Cleanup(func() { browserstore.Remove(setting) })
	if got := uistate.SettingKVGet(setting); got != "1" {
		t.Fatalf("the setting is %q", got)
	}

	// The next start has the dataset as it was saved last, and what is on the disk of the browser store.
	a, commits := bv6dJournal(t, false)
	browserstore.Barrier()
	browserstore.Reload(setting)
	if _, moved := a.GetSettingKV(setting); moved {
		t.Fatal("the dataset has the setting although it was never saved")
	}
	budget := a.Budgets()[0]
	start := budget.Limit
	budget.Limit = money.New(start.Amount+500, start.Currency)
	if err := a.PutBudgetAt(budget, time.Now()); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if got := uistate.SettingKVGet(setting); got != "1" {
			t.Fatalf("after the start the setting is %q", got)
		}
	}
	saved := make(chan error, 1)
	a.RequestDurable(func(r appstate.DurableResult) { saved <- r.Err })
	commit := waitSOLP2Commit(t, commits)
	times := 0
	for _, value := range commit.values {
		var record store.RecordChange
		if json.Unmarshal([]byte(value), &record) == nil && record.Table == "settingskv" && record.ID == setting {
			times++
		}
	}
	bv6dFinish(t, commit)
	if err := answerOf(t, saved); err != nil {
		t.Fatal(err)
	}
	if times != 1 || browserstore.GetString(setting) != "" {
		t.Errorf("the setting was moved %d times, and the old copy is %q", times, browserstore.GetString(setting))
	}

	undone := make(chan error, 1)
	undoLastChangeThen(false, func(err error) { undone <- err })
	bv6dFinish(t, waitSOLP2Commit(t, commits))
	if err := answerOf(t, undone); err != nil {
		t.Fatal(err)
	}
	if got, kept := a.Budgets()[0].Limit, uistate.SettingKVGet(setting); got != start || kept != "1" {
		t.Errorf("after one Undo the limit is %v, want %v, and the setting is %q", got, start, kept)
	}
}
