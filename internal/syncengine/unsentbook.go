// SPDX-License-Identifier: MIT

package syncengine

import (
	"fmt"
	"sync"

	"github.com/monstercameron/CashFlux/internal/conflictcheckpoint"
	"github.com/monstercameron/CashFlux/internal/id"
	"github.com/monstercameron/CashFlux/internal/store"
	"github.com/monstercameron/CashFlux/internal/syncstate"
)

// UnsentBook keeps an Unsent for each account and workspace, at the place that its functions reach.
type UnsentBook struct {
	// Read gives what is written for a scope, "" when nothing is.
	Read func(scope conflictcheckpoint.Scope) (string, error)
	// Replace writes next in the place of old, and fails when something else is there.
	Replace func(scope conflictcheckpoint.Scope, old, next string) error
	// Household is the whole household of a scope as it is saved now.
	Household func(scope conflictcheckpoint.Scope) ([]byte, error)
	// MoveOutbox, when set, writes entries into the outbox and removes moved batch IDs from the
	// unsent record in one transaction. It returns the outbox count for scope after the write, what
	// remains unsent afterwards, and whether the unsent record was updated (false when none of moved
	// remained on disk). Without it, Move uses separate Enqueue* and Replace calls.
	MoveOutbox func(scope conflictcheckpoint.Scope, entries []OutboxEntry, moved map[string]bool, forOthers func([]store.RecordChange) []store.RecordChange) (pending int, left string, applied bool, err error)

	write sync.Mutex // held by whoever reads an entry to write it again
	move  sync.Mutex // held while batches go to the outbox
}

// Scope is the entry of a workspace whose owner is written as rawOwner. ok is false for a household
// that belongs to no account yet.
func (b *UnsentBook) Scope(workspace, rawOwner string) (scope conflictcheckpoint.Scope, ok bool) {
	owner, _ := syncstate.ParseDatasetOwner(rawOwner, "")
	scope = conflictcheckpoint.Scope{ServerID: owner.ServerID, AccountID: owner.UserID, WorkspaceID: workspace}
	return scope, scope.Validate() == nil
}

// Add adds a save to an entry and hands the new text to put, for the caller to write it in one step
// with the household. The caller calls release when that is done, or when it could not be.
func (b *UnsentBook) Add(scope conflictcheckpoint.Scope, changes []store.RecordChange, whole bool, put func(text string)) (release func()) {
	if !whole && len(changes) == 0 {
		return func() {}
	}
	b.write.Lock()
	alone := b.move.TryLock()
	raw, err := b.Read(scope)
	// What cannot be read is written over, so everything has to be sent.
	put(ReadUnsent(raw).With(id.New(), changes, whole || err != nil, !alone).String())
	var once sync.Once
	return func() {
		once.Do(func() {
			if alone {
				b.move.Unlock()
			}
			b.write.Unlock()
		})
	}
}

// Move puts the unsent changes into the outbox of e and forgets them only when they are there.
// When MoveOutbox is set, the outbox and the unsent entry change in one transaction. A change
// that is moved twice, because the app was closed in between, keeps its id and is sent once.
func (b *UnsentBook) Move(e *Engine, scope conflictcheckpoint.Scope) error {
	b.move.Lock()
	defer b.move.Unlock()
	if b.MoveOutbox != nil {
		for {
			raw, err := b.Read(scope)
			if err != nil {
				return fmt.Errorf("read the unsent changes: %w", err)
			}
			batches := ReadUnsent(raw).Batches
			if len(batches) == 0 {
				return nil
			}
			var left string
			err = e.moveUnsent(batches, func() ([]byte, error) { return b.Household(scope) }, func(entries []OutboxEntry, moved map[string]bool, forOthers func([]store.RecordChange) []store.RecordChange) (int, bool, error) {
				b.write.Lock()
				defer b.write.Unlock()
				pending, remaining, applied, moveErr := b.MoveOutbox(scope, entries, moved, forOthers)
				left = remaining
				return pending, applied, moveErr
			})
			if err != nil {
				return fmt.Errorf("queue the unsent changes: %w", err)
			}
			if left == "" {
				return nil
			}
		}
	}
	for {
		raw, err := b.Read(scope)
		if err != nil {
			return fmt.Errorf("read the unsent changes: %w", err)
		}
		moved := map[string]bool{}
		for _, batch := range ReadUnsent(raw).Batches {
			if err := b.enqueue(e, scope, batch); err != nil {
				return fmt.Errorf("queue the unsent changes: %w", err)
			}
			moved[batch.ID] = true
		}
		if len(moved) == 0 {
			return nil
		}
		if err := b.forget(scope, moved); err != nil {
			return fmt.Errorf("mark the changes as queued: %w", err)
		}
	}
}

func (b *UnsentBook) enqueue(e *Engine, scope conflictcheckpoint.Scope, batch UnsentBatch) error {
	if !batch.Whole {
		return e.EnqueueRecords(batch.ID, batch.Changes)
	}
	household, err := b.Household(scope)
	if err != nil {
		return err
	}
	return e.EnqueueSnapshot(batch.ID, household)
}

func (b *UnsentBook) forget(scope conflictcheckpoint.Scope, moved map[string]bool) error {
	b.write.Lock()
	defer b.write.Unlock()
	raw, err := b.Read(scope)
	if err != nil {
		return err
	}
	return b.Replace(scope, raw, ReadUnsent(raw).Without(moved).String())
}

// Waits says that saved changes of a scope are not in the outbox, or that nobody can tell.
func (b *UnsentBook) Waits(scope conflictcheckpoint.Scope) bool {
	raw, err := b.Read(scope)
	return err != nil || raw != ""
}
