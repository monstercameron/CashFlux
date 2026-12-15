// SPDX-License-Identifier: MIT

package syncengine

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/monstercameron/CashFlux/internal/backendrpc"
	"github.com/monstercameron/CashFlux/internal/conflictcheckpoint"
	"github.com/monstercameron/CashFlux/internal/datasetguard"
	"github.com/monstercameron/CashFlux/internal/history"
	"github.com/monstercameron/CashFlux/internal/store"
	"github.com/monstercameron/CashFlux/internal/undosnap"
)

// RowHashes is the last shared revision of each record, stored only on
// the device. A missing row that used to have a hash denotes a deletion.
type RowHashes map[string]map[string]string

// Rows are keyed by durable IDs, so presentation order and JSON formatting
// cannot generate edits. Preference maps are compared one key at a time.
func sharedRows(raw []byte) (history.Snapshot, error) {
	ds, err := store.Import(raw)
	if err != nil {
		return nil, err
	}
	ds.Settings.OpenAIKey = ""
	canonical, err := store.Export(ds)
	if err != nil {
		return nil, err
	}
	rows, err := undosnap.ToSnapshot(canonical)
	if err != nil {
		return nil, err
	}
	for coll, entries := range rows {
		key, meta := strings.CutPrefix(coll, "_meta:")
		if meta && bytes.Equal(entries[key], []byte("null")) {
			delete(rows, coll)
		}
	}
	for _, key := range []string{"appState", "settingsState"} {
		coll := "_meta:" + key
		if raw := rows[coll][key]; len(raw) > 0 {
			var entries map[string]json.RawMessage
			if err := json.Unmarshal(raw, &entries); err != nil {
				return nil, err
			}
			delete(rows, coll)
			rows["kv:"+key] = entries
		}
	}
	return rows, nil
}

func encodeSharedRows(rows history.Snapshot) ([]byte, error) {
	for _, key := range []string{"appState", "settingsState"} {
		vals := rows["kv:"+key]
		delete(rows, "kv:"+key)
		if len(vals) > 0 {
			b, err := json.Marshal(vals)
			if err != nil {
				return nil, err
			}
			rows["_meta:"+key] = map[string]json.RawMessage{key: b}
		}
	}
	return undosnap.ToJSON(rows)
}

func rowHash(row json.RawMessage) string {
	if len(row) == 0 {
		return ""
	}
	var compact bytes.Buffer
	if json.Compact(&compact, row) == nil {
		return HashBytes(compact.Bytes())
	}
	return HashBytes(row)
}

func fingerprints(rows history.Snapshot) RowHashes {
	hashes := make(RowHashes, len(rows))
	for table, records := range rows {
		if len(records) == 0 {
			continue
		}
		hashes[table] = make(map[string]string, len(records))
		for id, raw := range records {
			hashes[table][id] = rowHash(raw)
		}
	}
	return hashes
}

// DatasetHash returns a digest independent of collection ordering and spacing.
func DatasetHash(raw []byte) (string, error) {
	rows, err := sharedRows(raw)
	if err != nil {
		return "", err
	}
	encoded, err := json.Marshal(fingerprints(rows))
	if err != nil {
		return "", err
	}
	return HashBytes(encoded), nil
}

// mergeShared retains edits on either side of the common baseline. A preference
// is supplied only after explicit review. Deletion versus edit is a collision.
func mergeShared(base RowHashes, local, remote []byte, prefer MergePreference) ([]byte, []RecordKey, error) {
	left, err := sharedRows(local)
	if err != nil {
		return nil, nil, err
	}
	right, err := sharedRows(remote)
	if err != nil {
		return nil, nil, err
	}
	keys := map[RecordKey]struct{}{}
	for table, rows := range base {
		for id := range rows {
			keys[RecordKey{table, id}] = struct{}{}
		}
	}
	for _, snap := range []history.Snapshot{left, right} {
		for table, rows := range snap {
			for id := range rows {
				keys[RecordKey{table, id}] = struct{}{}
			}
		}
	}
	collisions := map[RecordKey]struct{}{}
	for k := range keys {
		t, id := k.Table, k.ID
		mine, theirs := left[t][id], right[t][id]
		if rowHash(mine) == rowHash(theirs) || rowHash(mine) == base[t][id] {
			continue
		}
		if rowHash(theirs) != base[t][id] {
			collisions[k] = struct{}{}
			if prefer != PreferLocal {
				continue
			}
		}
		if len(mine) == 0 {
			delete(right[t], id)
			continue
		}
		if right[t] == nil {
			right[t] = map[string]json.RawMessage{}
		}
		right[t][id] = mine
	}
	merged, err := encodeSharedRows(right)
	return merged, sortedRecordKeys(collisions), err
}

func (e *Engine) revision() uint64 {
	if e.cfg.LocalRevision != nil {
		return e.cfg.LocalRevision()
	}
	return 0
}

func (e *Engine) portable(ctx context.Context, raw []byte) ([]byte, error) {
	if e.cfg.Portable != nil {
		return e.cfg.Portable(ctx, raw)
	}
	return raw, nil
}

// A baseline always describes an applied or acknowledged prefix, never the
// current contents of a dirty editor observed after a network round trip.
func setBaseline(cursor *WorkspaceCursor, raw []byte) error {
	rows, err := sharedRows(raw)
	if err != nil {
		return err
	}
	cursor.ReviewedHash = ""
	cursor.BaseRows = fingerprints(rows)
	cursor.LastSyncedHash = HashBytes(raw)
	return nil
}

func (e *Engine) queueCopy(cursor WorkspaceCursor, raw []byte) error {
	entries, err := e.state.LoadOutbox()
	if err != nil {
		return err
	}
	entries = ClearOutboxForScope(entries, e.cfg.Scope)
	return e.state.SaveOutbox(EnqueueOutbox(entries, OutboxEntry{
		ChangeID: e.nextID(), ServerID: e.cfg.Scope.ServerID, AccountID: e.cfg.Scope.AccountID,
		WorkspaceID: e.cfg.Scope.WorkspaceID, DeviceID: e.cfg.DeviceID, BaseSeq: cursor.AppliedSeq,
		Kind: BatchKindSnapshot, SnapshotJSON: raw, QueuedAt: e.cfg.Now(),
	}))
}

// reconcileDevice compares a complete, verified relay prefix to the durable
// device baseline. Unknown ancestry is never permission to replace either copy.
func (e *Engine) reconcileDevice(ctx context.Context, c *WorkspaceCursor, remote []byte, head, snapSeq int64) error {
	revision := e.revision()
	raw, err := e.local.ExportRedactedJSON()
	if err != nil {
		return err
	}
	local, err := e.portable(ctx, raw)
	if err != nil {
		return err
	}
	server, err := e.portable(ctx, remote)
	if err != nil {
		return err
	}
	lhash, err := DatasetHash(local)
	if err != nil {
		return err
	}
	rhash, err := DatasetHash(server)
	if err != nil {
		return err
	}
	current := func() error {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if revision != e.revision() {
			return ErrConflictCopyOutdated
		}
		return nil
	}
	if err := current(); err != nil {
		return err
	}
	target := server
	if lhash != rhash && e.cfg.HasLocalDataset() {
		if len(c.BaseRows) > 0 {
			merged, collisions, err := mergeShared(c.BaseRows, local, server, "")
			if err != nil {
				return err
			}
			if len(collisions) > 0 {
				return e.enterConflictLocked(*c, server, head, collisions, nil)
			}
			target = merged
		} else if c.LastSyncedHash == "" || (HashBytes(raw) != c.LastSyncedHash && HashBytes(local) != c.LastSyncedHash) {
			// Older cursors have no common row history. Compare attachment
			// representations before asking the owner to review both copies.
			_, same, err := e.compareCurrentClient(ctx, server)
			if err != nil {
				return err
			}
			if !same {
				return e.enterConflictLocked(*c, server, head, nil, nil)
			}
			target = local
		}
	}
	hash, err := DatasetHash(target)
	if err != nil {
		return err
	}
	if CheckDestructiveGuard(local, target, false) != nil || CheckDestructiveGuard(server, target, false) != nil {
		return e.enterConflictLocked(*c, server, head, nil, nil)
	}
	if err := current(); err != nil {
		return err
	}
	if hash != lhash {
		if err := e.local.ApplyRemoteSnapshot(target); err != nil {
			return fmt.Errorf("apply reconciled records: %w", err)
		}
	}
	c.AppliedSeq = head
	if snapSeq > c.SnapshotSeq {
		c.SnapshotSeq = snapSeq
	}
	c.ChangesSinceSnapshot = int(head - c.SnapshotSeq)
	if hash == rhash && hash != lhash {
		// The browser may normalize device settings during import.
		after, exportErr := e.local.ExportRedactedJSON()
		if exportErr != nil {
			return exportErr
		}
		server, err = e.portable(ctx, after)
		if err != nil {
			return err
		}
	}
	if err := setBaseline(c, server); err != nil {
		return err
	}
	if hash != rhash {
		if err := e.queueCopy(*c, target); err != nil {
			return err
		}
	} else {
		entries, err := e.state.LoadOutbox()
		if err != nil {
			return err
		}
		if len(OutboxForScope(entries, e.cfg.Scope)) > 0 {
			if err := e.state.SaveOutbox(ClearOutboxForScope(entries, e.cfg.Scope)); err != nil {
				return err
			}
		}
	}
	return e.state.SaveCursor(*c)
}

// relayCopy reconstructs the remote version without contaminating it with
// local pending changes. A missing page is a retry, never an empty snapshot.
func (e *Engine) relayCopy(ctx context.Context, knownHead int64) ([]byte, int64, int64, error) {
	snap, err := e.transport.GetSnapshot(ctx, backendrpc.GetSnapshotRequest{Workspace: e.cfg.Scope.WorkspaceID})
	if err != nil {
		return nil, 0, 0, err
	}
	var raw []byte
	if snap.Found {
		raw, err = e.cipher.Decrypt(ctx, snap.Blob)
		if err != nil {
			return nil, 0, 0, err
		}
	} else if snap.CoversSeq != 0 {
		return nil, 0, 0, errLogMoved
	}
	tail, head, err := e.fetchAndDecryptChangesLocked(ctx, snap.CoversSeq, max(knownHead, snap.CoversSeq), &WorkspaceCursor{})
	if err != nil {
		return nil, 0, 0, err
	}
	if !snap.Found && (len(tail) == 0 || tail[0].Kind != BatchKindSnapshot) {
		return nil, 0, 0, errors.New("syncengine: missing initial snapshot, keeping device data")
	}
	data, err := materializeSnapshotWithBatches(raw, tail)
	return data, head, snap.CoversSeq, err
}

func sameDataset(a, b []byte) bool {
	ah, err := DatasetHash(a)
	if err != nil {
		return false
	}
	bh, err := DatasetHash(b)
	return err == nil && ah == bh
}

func (r RowHashes) counts() datasetguard.Counts {
	return datasetguard.Counts{
		Transactions: len(r["transactions"]), Accounts: len(r["accounts"]),
		Categories: len(r["categories"]), Budgets: len(r["budgets"]), Goals: len(r["goals"]),
	}
}

// During an upgrade a local commit can predate its outbox entry. When
// nothing was queued, compare the live copy to the last confirmed revision.
// Do not invent a new baseline just because a queue happens to be empty.
func (e *Engine) prepareDevicePush(ctx context.Context, c *WorkspaceCursor) ([]byte, error) {
	entries, err := e.state.LoadOutbox()
	if err != nil {
		return nil, err
	}
	mine := OutboxForScope(entries, e.cfg.Scope)
	raw, err := e.local.ExportRedactedJSON()
	if err != nil {
		return nil, err
	}
	local, err := e.portable(ctx, raw)
	if err != nil {
		return nil, err
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	rows, err := sharedRows(local)
	if err != nil {
		return nil, err
	}
	current := fingerprints(rows)
	unchanged := equalHashes(current, c.BaseRows)
	// The pull guard alone cannot detect a local replacement when the
	// relay head is unchanged. Bind confirmation to the exact reviewed
	// dataset and clear it on the next baseline.
	if !unchanged && datasetguard.Check(c.BaseRows.counts(), current.counts(), datasetguard.DefaultPolicy).Destructive {
		digest, err := DatasetHash(local)
		if err != nil {
			return nil, err
		}
		if c.ReviewedHash != digest {
			remote, head, _, err := e.relayCopy(ctx, c.AppliedSeq)
			if err != nil {
				return nil, err
			}
			if head != c.AppliedSeq {
				return nil, errLogMoved
			}
			return nil, e.enterConflictLocked(*c, remote, head, nil, nil)
		}
	}
	if unchanged && len(mine) > 0 {
		// The edit was reverted, or already present in the pulled copy.
		if err := e.state.SaveOutbox(ClearOutboxForScope(entries, e.cfg.Scope)); err != nil {
			return nil, err
		}
		mine = nil
	}
	if !unchanged && (c.AppliedSeq == 0 || !coversLocalChanges(c.BaseRows, current, mine)) {
		if err := e.queueCopy(*c, local); err != nil {
			return nil, err
		}
	}
	return local, nil
}

func equalHashes(a, b RowHashes) bool {
	if len(a) != len(b) {
		return false
	}
	for t, rows := range a {
		if len(rows) != len(b[t]) {
			return false
		}
		for id, h := range rows {
			if h != b[t][id] {
				return false
			}
		}
	}
	return true
}

// Only send a delta when the queued keys explain the complete transition.
// Imports, attachments, mixed unqueued edits and nontrivial table mappings
// use a complete copy of the current reconciled dataset instead.
func coversLocalChanges(base, current RowHashes, entries []OutboxEntry) bool {
	if len(entries) == 0 {
		return false
	}
	pending := make(map[RecordKey]string)
	for _, entry := range entries {
		if entry.Kind != BatchKindRecords {
			return false
		}
		for _, c := range entry.Changes {
			if c.Table == "settings" || c.Table == "appkv" || c.Table == "settingskv" || c.Table == "artifacts" {
				return false
			}
			pending[RecordKey{c.Table, c.ID}] = rowHash(c.After)
		}
	}
	for k, h := range pending {
		if current[k.Table][k.ID] != h {
			return false
		}
	}
	for _, set := range []RowHashes{base, current} {
		for table, rows := range set {
			for id := range rows {
				if current[table][id] != base[table][id] {
					if _, ok := pending[RecordKey{table, id}]; !ok {
						return false
					}
				}
			}
		}
	}
	return true
}

// BootstrapCursor binds a fresh encrypted local checkpoint to the exact
// authenticated log prefix named in its compatibility copy.
func BootstrapCursor(scope conflictcheckpoint.Scope, seq int64, raw []byte) (WorkspaceCursor, error) {
	c := WorkspaceCursor{ServerID: scope.ServerID, AccountID: scope.AccountID, WorkspaceID: scope.WorkspaceID, AppliedSeq: seq, MirroredSeq: seq}
	if scope.Validate() != nil || seq <= 0 {
		return c, errors.New("invalid bootstrap scope or revision")
	}
	err := setBaseline(&c, raw)
	return c, err
}
