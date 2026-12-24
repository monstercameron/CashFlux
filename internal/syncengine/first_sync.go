// SPDX-License-Identifier: MIT

package syncengine

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"

	"github.com/monstercameron/CashFlux/internal/store"
)

// StageWholeCopyIfFirstSync queues a non-bare local household as a snapshot before
// the first v2 sync (cursor.AppliedSeq == 0) when the outbox is empty and no conflict
// is open. Check, ID allocation, and enqueue run atomically under e.opMu so a
// concurrent RequestSync or Enqueue can never race on deviceCounter or interleave
// a late/duplicate whole copy.
func (e *Engine) StageWholeCopyIfFirstSync() error {
	e.opMu.Lock()
	defer e.opMu.Unlock()

	if e.isSample() {
		return nil
	}
	if e.cfg.HasLocalDataset != nil && !e.cfg.HasLocalDataset() {
		return nil
	}
	cursor, err := e.state.LoadCursor(e.cfg.Scope)
	if err != nil {
		return err
	}
	if cursor.AppliedSeq != 0 {
		return nil
	}
	conflict, err := e.state.LoadConflict(e.cfg.Scope)
	if err != nil {
		return err
	}
	if conflict != nil {
		return nil
	}
	outbox, err := e.state.LoadOutbox()
	if err != nil {
		return err
	}
	if len(OutboxForScope(outbox, e.cfg.Scope)) > 0 {
		return nil
	}
	raw, err := e.local.ExportRedactedJSON()
	if err != nil {
		return err
	}
	if len(raw) == 0 {
		return nil
	}
	if !json.Valid(raw) {
		return errors.New("syncengine: snapshot JSON is invalid")
	}
	bare, err := isBareDatasetJSON(raw)
	if err != nil {
		return err
	}
	if bare {
		return nil
	}
	return e.enqueueSnapshotLocked(e.nextID(), raw)
}

// ResolveAfterPreserve loads the active conflict and current local household together
// under e.opMu, releases e.opMu while running preserve (so async storage I/O cannot
// deadlock), re-checks under e.opMu that the same conflict is still active, and only
// then calls resolve (which acquires e.opMu itself).
func (e *Engine) ResolveAfterPreserve(
	ctx context.Context,
	preserve func(StoredConflict, []byte) error,
	resolve func() error,
) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	e.opMu.Lock()
	conflict, err := e.state.LoadConflict(e.cfg.Scope)
	if err != nil {
		e.opMu.Unlock()
		return err
	}
	if conflict == nil {
		e.opMu.Unlock()
		return ErrNoActiveConflict
	}
	localJSON, err := e.local.ExportRedactedJSON()
	e.opMu.Unlock()
	if err != nil {
		return fmt.Errorf("export local conflict copy: %w", err)
	}
	if err := preserve(*conflict, localJSON); err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	e.opMu.Lock()
	current, err := e.state.LoadConflict(e.cfg.Scope)
	e.opMu.Unlock()
	if err != nil {
		return err
	}
	if current == nil || current.Checkpoint.ID != conflict.Checkpoint.ID {
		return ErrNoActiveConflict
	}
	return resolve()
}

// isBareDatasetJSON mirrors device.IsBare for portable snapshots so first-sync staging
// skips households containing only the default single member and audit entries.
func isBareDatasetJSON(raw []byte) (bool, error) {
	ds, err := store.Import(raw)
	if err != nil {
		return false, err
	}
	ds.AuditEntries = nil
	if len(ds.Members) == 1 {
		ds.Members = nil
	}
	records := reflect.ValueOf(ds)
	for i := range records.NumField() {
		if f := records.Field(i); f.Kind() == reflect.Slice && f.Len() > 0 {
			return false, nil
		}
	}
	return true, nil
}
