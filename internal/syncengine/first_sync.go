// SPDX-License-Identifier: MIT

package syncengine

import (
	"context"
	"fmt"
	"reflect"

	"github.com/monstercameron/CashFlux/internal/store"
)

// StageWholeCopyIfFirstSync queues a non-bare local household as a snapshot before
// the first v2 sync (cursor.AppliedSeq == 0) when the outbox is empty and no conflict
// is open. With PreserveConflict left nil, this prevents an old whole copy from being
// silently overwritten by a server snapshot on first connect.
func (e *Engine) StageWholeCopyIfFirstSync() error {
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
	bare, err := isBareDatasetJSON(raw)
	if err != nil {
		return err
	}
	if bare {
		return nil
	}
	return e.EnqueueSnapshot(e.nextID(), raw)
}

// ResolveAfterPreserve loads the active conflict, exports the current local household,
// and runs preserve before calling resolve. If loading, exporting, or preserving fails,
// resolve is never called so neither copy is lost.
func (e *Engine) ResolveAfterPreserve(
	ctx context.Context,
	preserve func(StoredConflict, []byte) error,
	resolve func() error,
) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	conflict, err := e.state.LoadConflict(e.cfg.Scope)
	if err != nil {
		return err
	}
	if conflict == nil {
		return ErrNoActiveConflict
	}
	localJSON, err := e.local.ExportRedactedJSON()
	if err != nil {
		return fmt.Errorf("export local conflict copy: %w", err)
	}
	if err := preserve(*conflict, localJSON); err != nil {
		return err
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
