// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package server

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/binary"
	"encoding/hex"
	"fmt"
	"time"
)

// formatSortableTime formats UTC timestamps with fixed-width nanoseconds so
// SQLite TEXT < / <= comparisons always match chronological order (unlike
// time.RFC3339Nano, which omits fractional digits on whole seconds and sorts
// ".5Z" before "Z").
const blobSyncTimeFormat = "2006-01-02T15:04:05.000000000Z"

func formatSortableTime(t time.Time) string {
	return t.UTC().Format(blobSyncTimeFormat)
}

type storedChange struct {
	ChangeID, DeviceID string
	Seq                int64
	Blob               []byte
	ChainHash          string
}

// computeChainHash derives the deterministic rolling log fingerprint for one change entry.
// Using explicit NUL delimiters and fixed-width big-endian sequence encoding ensures no two
// distinct (prevHash, seq, changeID, blob) tuples share an input framing.
func computeChainHash(prevHash string, seq int64, changeID string, blob []byte) string {
	blobSum := sha256.Sum256(blob)
	h := sha256.New()
	h.Write([]byte(prevHash))
	h.Write([]byte{0})
	var seqBuf [8]byte
	binary.BigEndian.PutUint64(seqBuf[:], uint64(seq)) // #nosec G115 -- only the eight bytes of seq go into the hash; every int64 maps to its own value.
	h.Write(seqBuf[:])
	h.Write([]byte{0})
	h.Write([]byte(changeID))
	h.Write([]byte{0})
	h.Write(blobSum[:])
	return hex.EncodeToString(h.Sum(nil))
}

type rowQuerier interface {
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

// lookupChainHashTx resolves the chain hash at seq within an existing read or write transaction.
// It checks change_log first, then change_hash (retained after retention pruning), then
// ws_snapshot (for pruned prefixes whose snapshot covers seq), and finally ws_head when seq == head.
func lookupChainHashTx(ctx context.Context, q rowQuerier, userID, workspaceID string, seq, head int64, headHash string) (string, bool, error) {
	if seq <= 0 {
		return "", false, nil
	}
	var h string
	err := q.QueryRowContext(ctx, `SELECT chain_hash FROM change_log WHERE user_id=? AND workspace_id=? AND seq=?`, userID, workspaceID, seq).Scan(&h)
	if err == nil {
		if h != "" {
			return h, true, nil
		}
		if seq == head && headHash != "" {
			return headHash, true, nil
		}
		return "", false, nil
	}
	if err != sql.ErrNoRows {
		return "", false, fmt.Errorf("blob sync: lookup chain hash at seq %d: %w", seq, err)
	}
	err = q.QueryRowContext(ctx, `SELECT chain_hash FROM change_hash WHERE user_id=? AND workspace_id=? AND seq=?`, userID, workspaceID, seq).Scan(&h)
	if err == nil {
		if h != "" {
			return h, true, nil
		}
	} else if err != sql.ErrNoRows {
		return "", false, fmt.Errorf("blob sync: lookup pruned chain hash at seq %d: %w", seq, err)
	}
	err = q.QueryRowContext(ctx, `SELECT covers_hash FROM ws_snapshot WHERE user_id=? AND workspace_id=? AND covers_seq=?`, userID, workspaceID, seq).Scan(&h)
	if err == nil {
		if h != "" {
			return h, true, nil
		}
		if seq == head && headHash != "" {
			return headHash, true, nil
		}
		return "", false, nil
	}
	if err != sql.ErrNoRows {
		return "", false, fmt.Errorf("blob sync: lookup snapshot hash at seq %d: %w", seq, err)
	}
	if seq == head && headHash != "" {
		return headHash, true, nil
	}
	return "", false, nil
}

// migrateTo24 adds rolling chain-hash columns to change_log, ws_head, and ws_snapshot,
// creates change_hash to retain hashes after retention pruning, and deterministically
// backfills hashes for existing rows one blob at a time.
func (s *Store) migrateTo24() error {
	tx, err := s.db.Begin()
	if err != nil {
		return fmt.Errorf("server store: migrate v24 begin: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	addCol := func(table, col string) error {
		has, err := tableHasColumnTx(tx, table, col)
		if err != nil {
			return fmt.Errorf("server store: migrate v24 inspect %s: %w", table, err)
		}
		if has {
			return nil
		}
		stmt := fmt.Sprintf("ALTER TABLE %s ADD COLUMN %s TEXT NOT NULL DEFAULT ''", table, col)
		if _, err := tx.Exec(stmt); err != nil {
			return fmt.Errorf("server store: migrate v24 add %s.%s: %w", table, col, err)
		}
		return nil
	}
	if err := addCol("change_log", "chain_hash"); err != nil {
		return err
	}
	if err := addCol("ws_head", "head_hash"); err != nil {
		return err
	}
	if err := addCol("ws_snapshot", "covers_hash"); err != nil {
		return err
	}
	if _, err := tx.Exec(`CREATE TABLE IF NOT EXISTS change_hash (
  user_id TEXT NOT NULL, workspace_id TEXT NOT NULL, seq INTEGER NOT NULL,
  chain_hash TEXT NOT NULL, PRIMARY KEY(user_id, workspace_id, seq)
)`); err != nil {
		return fmt.Errorf("server store: migrate v24 create change_hash: %w", err)
	}

	// Read only row keys first so blobs are fetched and hashed one at a time.
	type rowKey struct {
		userID, workspaceID string
		seq                 int64
	}
	type wsKey struct{ userID, workspaceID string }
	rows, err := tx.Query(`SELECT user_id, workspace_id, seq FROM change_log ORDER BY user_id, workspace_id, seq ASC`)
	if err != nil {
		return fmt.Errorf("server store: migrate v24 read change_log keys: %w", err)
	}
	var keys []rowKey
	for rows.Next() {
		var k rowKey
		if err := rows.Scan(&k.userID, &k.workspaceID, &k.seq); err != nil {
			_ = rows.Close()
			return fmt.Errorf("server store: migrate v24 scan change_log key: %w", err)
		}
		keys = append(keys, k)
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		return fmt.Errorf("server store: migrate v24 iterate change_log keys: %w", err)
	}
	if err := rows.Close(); err != nil {
		return fmt.Errorf("server store: migrate v24 close change_log keys: %w", err)
	}

	prev := map[wsKey]string{}
	for _, k := range keys {
		var changeID, chainHash string
		var blob []byte
		if err := tx.QueryRow(
			`SELECT change_id, blob, chain_hash FROM change_log WHERE user_id=? AND workspace_id=? AND seq=?`,
			k.userID, k.workspaceID, k.seq,
		).Scan(&changeID, &blob, &chainHash); err != nil {
			return fmt.Errorf("server store: migrate v24 read change_log row %d: %w", k.seq, err)
		}
		wk := wsKey{k.userID, k.workspaceID}
		h := chainHash
		if h == "" {
			h = computeChainHash(prev[wk], k.seq, changeID, blob)
			if _, err := tx.Exec(`UPDATE change_log SET chain_hash=? WHERE user_id=? AND workspace_id=? AND seq=?`, h, k.userID, k.workspaceID, k.seq); err != nil {
				return fmt.Errorf("server store: migrate v24 update change_log hash: %w", err)
			}
		}
		prev[wk] = h
	}
	if _, err := tx.Exec(`
UPDATE ws_head
SET head_hash = COALESCE((
  SELECT c.chain_hash FROM change_log c
  WHERE c.user_id = ws_head.user_id
    AND c.workspace_id = ws_head.workspace_id
    AND c.seq = ws_head.next_seq - 1
), '')
WHERE head_hash = ''`); err != nil {
		return fmt.Errorf("server store: migrate v24 backfill ws_head.head_hash: %w", err)
	}
	if _, err := tx.Exec(`
UPDATE ws_snapshot
SET covers_hash = COALESCE((
  SELECT c.chain_hash FROM change_log c
  WHERE c.user_id = ws_snapshot.user_id
    AND c.workspace_id = ws_snapshot.workspace_id
    AND c.seq = ws_snapshot.covers_seq
), '')
WHERE covers_hash = ''`); err != nil {
		return fmt.Errorf("server store: migrate v24 backfill ws_snapshot.covers_hash: %w", err)
	}
	if _, err := tx.Exec(`INSERT INTO schema_meta(id, version) VALUES(1, 24) ON CONFLICT(id) DO UPDATE SET version = excluded.version`); err != nil {
		return fmt.Errorf("server store: migrate v24 version: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("server store: migrate v24 commit: %w", err)
	}
	return nil
}

func tableHasColumnTx(tx *sql.Tx, table, column string) (bool, error) {
	rows, err := tx.Query(fmt.Sprintf("SELECT name FROM pragma_table_info('%s')", table))
	if err != nil {
		return false, err
	}
	defer rows.Close()
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			return false, err
		}
		if name == column {
			return true, nil
		}
	}
	return false, rows.Err()
}

func (s *Store) appendBlobChanges(ctx context.Context, userID, workspaceID string, changes []storedChange, expectedHead *int64, expectedHash string, baseSeq *int64, baseHash string, now time.Time) (seqs []int64, head int64, headHash string, seqHashes []string, err error) {
	conn, err := s.db.Conn(ctx)
	if err != nil {
		return nil, 0, "", nil, fmt.Errorf("blob sync: acquire connection: %w", err)
	}
	defer conn.Close()
	if _, err := conn.ExecContext(ctx, `BEGIN IMMEDIATE`); err != nil {
		return nil, 0, "", nil, fmt.Errorf("blob sync: begin append: %w", err)
	}
	committed := false
	defer func() {
		if !committed {
			_, _ = conn.ExecContext(context.Background(), `ROLLBACK`)
		}
	}()
	var deleted string
	err = conn.QueryRowContext(ctx, `SELECT deleted_at FROM ws_head WHERE user_id=? AND workspace_id=?`, userID, workspaceID).Scan(&deleted)
	if err != nil && err != sql.ErrNoRows {
		return nil, 0, "", nil, fmt.Errorf("blob sync: read workspace head: %w", err)
	}
	if deleted != "" {
		return nil, 0, "", nil, errWorkspaceDeleted
	}
	if err == sql.ErrNoRows {
		if _, err := conn.ExecContext(ctx, `INSERT INTO ws_head(user_id,workspace_id,next_seq,head_hash) VALUES(?,?,1,'')`, userID, workspaceID); err != nil {
			return nil, 0, "", nil, fmt.Errorf("blob sync: create workspace head: %w", err)
		}
	}
	var nextSeq int64
	if err := conn.QueryRowContext(ctx, `SELECT next_seq,head_hash FROM ws_head WHERE user_id=? AND workspace_id=?`, userID, workspaceID).Scan(&nextSeq, &headHash); err != nil {
		return nil, 0, "", nil, fmt.Errorf("blob sync: read next sequence: %w", err)
	}
	if nextSeq > 1 && headHash == "" {
		if h, ok, hErr := lookupChainHashTx(ctx, conn, userID, workspaceID, nextSeq-1, nextSeq-1, ""); hErr != nil {
			return nil, 0, "", nil, hErr
		} else if ok {
			headHash = h
		}
	}
	// Check under the same write lock as sequence allocation. A retry of an
	// already committed batch still returns its original receipts.
	stale := expectedHead != nil && *expectedHead != nextSeq-1
	if !stale && expectedHead != nil && expectedHash != "" {
		stale = headHash != expectedHash
	}
	if !stale && baseSeq != nil && baseHash != "" {
		if *baseSeq > nextSeq-1 {
			stale = true
		} else if *baseSeq > 0 {
			atHash, ok, hErr := lookupChainHashTx(ctx, conn, userID, workspaceID, *baseSeq, nextSeq-1, headHash)
			if hErr != nil {
				return nil, 0, "", nil, hErr
			}
			// If the hash is unknown (e.g., pruned before v24), fall back to the sequence check.
			if ok && atHash != baseHash {
				stale = true
			}
		}
	}
	if unseen, sErr := unseenSeal(ctx, conn, userID, workspaceID, expectedHead, baseSeq); sErr != nil {
		return nil, 0, "", nil, sErr
	} else if unseen {
		stale = true
	}
	seqs = make([]int64, len(changes))
	seqHashes = make([]string, len(changes))
	advanced := false
	for i, change := range changes {
		var seq int64
		var existingHash string
		err := conn.QueryRowContext(ctx, `SELECT seq,chain_hash FROM change_log WHERE user_id=? AND workspace_id=? AND change_id=?`, userID, workspaceID, change.ChangeID).Scan(&seq, &existingHash)
		if err == nil {
			seqs[i] = seq
			seqHashes[i] = existingHash
			continue
		}
		if err != sql.ErrNoRows {
			return nil, 0, "", nil, fmt.Errorf("blob sync: check idempotency key: %w", err)
		}
		if stale {
			return nil, 0, "", nil, errHeadChanged
		}
		seq = nextSeq
		chainHash := computeChainHash(headHash, seq, change.ChangeID, change.Blob)
		if _, err := conn.ExecContext(ctx, `INSERT INTO change_log(user_id,workspace_id,seq,change_id,device_id,size,created_at,blob,chain_hash) VALUES(?,?,?,?,?,?,?,?,?)`, userID, workspaceID, seq, change.ChangeID, change.DeviceID, len(change.Blob), formatSortableTime(now), change.Blob, chainHash); err != nil {
			return nil, 0, "", nil, fmt.Errorf("blob sync: append change: %w", err)
		}
		headHash = chainHash
		nextSeq++
		advanced = true
		seqs[i] = seq
		seqHashes[i] = chainHash
	}
	if advanced {
		if _, err := conn.ExecContext(ctx, `UPDATE ws_head SET next_seq=?,head_hash=? WHERE user_id=? AND workspace_id=?`, nextSeq, headHash, userID, workspaceID); err != nil {
			return nil, 0, "", nil, fmt.Errorf("blob sync: advance sequence: %w", err)
		}
	}
	if _, err := conn.ExecContext(ctx, `COMMIT`); err != nil {
		return nil, 0, "", nil, fmt.Errorf("blob sync: commit append: %w", err)
	}
	committed = true
	return seqs, nextSeq - 1, headHash, seqHashes, nil
}

var errHeadChanged = fmt.Errorf("workspace head changed")
var errSealedAnew = fmt.Errorf("workspace has been sealed with another passcode")
var errWorkspaceDeleted = fmt.Errorf("workspace has been deleted")

func (s *Store) listBlobChanges(ctx context.Context, userID, workspaceID string, since int64, limit int) ([]storedChange, int64, string, string, bool, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, 0, "", "", false, fmt.Errorf("blob sync: begin list: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	var head int64
	var headHash, deleted string
	err = tx.QueryRowContext(ctx, `SELECT next_seq-1,head_hash,deleted_at FROM ws_head WHERE user_id=? AND workspace_id=?`, userID, workspaceID).Scan(&head, &headHash, &deleted)
	if err == sql.ErrNoRows {
		return nil, 0, "", "", false, nil
	}
	if err != nil {
		return nil, 0, "", "", false, fmt.Errorf("blob sync: read head: %w", err)
	}
	if deleted != "" {
		return nil, head, headHash, "", false, errWorkspaceDeleted
	}
	var sinceHash string
	var sinceHashUnknown bool
	if since > 0 && since <= head {
		h, ok, hErr := lookupChainHashTx(ctx, tx, userID, workspaceID, since, head, headHash)
		if hErr != nil {
			return nil, head, headHash, "", false, hErr
		}
		sinceHash = h
		sinceHashUnknown = !ok
	}
	rows, err := tx.QueryContext(ctx, `SELECT seq,change_id,device_id,blob,chain_hash FROM change_log WHERE user_id=? AND workspace_id=? AND seq>? AND seq<=? ORDER BY seq LIMIT ?`, userID, workspaceID, since, head, limit)
	if err != nil {
		return nil, head, headHash, sinceHash, sinceHashUnknown, fmt.Errorf("blob sync: list changes: %w", err)
	}
	defer rows.Close()
	var out []storedChange
	pageBytes := 0
	for rows.Next() {
		var c storedChange
		if err := rows.Scan(&c.Seq, &c.ChangeID, &c.DeviceID, &c.Blob, &c.ChainHash); err != nil {
			return nil, head, headHash, sinceHash, sinceHashUnknown, fmt.Errorf("blob sync: scan change: %w", err)
		}
		// Keep large copies on their own page. The head advertises the
		// remaining tail, including when a page ends before the row limit.
		if len(out) > 0 && pageBytes+len(c.Blob) > 4<<20 {
			break
		}
		out = append(out, c)
		pageBytes += len(c.Blob)
	}
	if err := rows.Err(); err != nil {
		return nil, head, headHash, sinceHash, sinceHashUnknown, fmt.Errorf("blob sync: iterate changes: %w", err)
	}
	return out, head, headHash, sinceHash, sinceHashUnknown, nil
}

func (s *Store) putBlobSnapshot(ctx context.Context, userID, workspaceID string, covers int64, blob []byte, retention time.Duration, now time.Time) (bool, error) {
	conn, err := s.db.Conn(ctx)
	if err != nil {
		return false, fmt.Errorf("blob sync: acquire snapshot connection: %w", err)
	}
	defer conn.Close()
	if _, err := conn.ExecContext(ctx, `BEGIN IMMEDIATE`); err != nil {
		return false, fmt.Errorf("blob sync: begin snapshot: %w", err)
	}
	committed := false
	defer func() {
		if !committed {
			_, _ = conn.ExecContext(context.Background(), `ROLLBACK`)
		}
	}()
	var head int64
	var headHash, deleted string
	err = conn.QueryRowContext(ctx, `SELECT next_seq-1,head_hash,deleted_at FROM ws_head WHERE user_id=? AND workspace_id=?`, userID, workspaceID).Scan(&head, &headHash, &deleted)
	if err == sql.ErrNoRows {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("blob sync: read snapshot head: %w", err)
	}
	if deleted != "" {
		return false, errWorkspaceDeleted
	}
	var max int64
	err = conn.QueryRowContext(ctx, `SELECT COALESCE(MAX(covers_seq),0) FROM ws_snapshot WHERE user_id=? AND workspace_id=?`, userID, workspaceID).Scan(&max)
	if err != nil {
		return false, fmt.Errorf("blob sync: read snapshot cursor: %w", err)
	}
	if covers <= max || covers > head {
		return false, nil
	}
	coversHash, _, err := lookupChainHashTx(ctx, conn, userID, workspaceID, covers, head, headHash)
	if err != nil {
		return false, err
	}
	if _, err := conn.ExecContext(ctx, `INSERT INTO ws_snapshot(user_id,workspace_id,covers_seq,covers_hash,created_at,blob) VALUES(?,?,?,?,?,?)`, userID, workspaceID, covers, coversHash, formatSortableTime(now), blob); err != nil {
		return false, fmt.Errorf("blob sync: put snapshot: %w", err)
	}
	if _, err := conn.ExecContext(ctx, `DELETE FROM ws_snapshot WHERE user_id=? AND workspace_id=? AND covers_seq NOT IN (SELECT covers_seq FROM ws_snapshot WHERE user_id=? AND workspace_id=? ORDER BY covers_seq DESC LIMIT 3)`, userID, workspaceID, userID, workspaceID); err != nil {
		return false, fmt.Errorf("blob sync: prune snapshots: %w", err)
	}
	if retention > 0 {
		cutoff := formatSortableTime(now.Add(-retention))
		if _, err := conn.ExecContext(ctx, `INSERT OR REPLACE INTO change_hash(user_id,workspace_id,seq,chain_hash) SELECT user_id,workspace_id,seq,chain_hash FROM change_log WHERE user_id=? AND workspace_id=? AND seq<=? AND created_at<? AND chain_hash<>''`, userID, workspaceID, covers, cutoff); err != nil {
			return false, fmt.Errorf("blob sync: retain pruned change hashes: %w", err)
		}
		if _, err := conn.ExecContext(ctx, `DELETE FROM change_log WHERE user_id=? AND workspace_id=? AND seq<=? AND created_at<?`, userID, workspaceID, covers, cutoff); err != nil {
			return false, fmt.Errorf("blob sync: prune changes: %w", err)
		}
	}
	if _, err := conn.ExecContext(ctx, `COMMIT`); err != nil {
		return false, fmt.Errorf("blob sync: commit snapshot: %w", err)
	}
	committed = true
	return true, nil
}

func (s *Store) getBlobSnapshot(ctx context.Context, userID, workspaceID string) (int64, string, []byte, bool, error) {
	var n int64
	var h string
	var b []byte
	err := s.db.QueryRowContext(ctx, `SELECT covers_seq,covers_hash,blob FROM ws_snapshot WHERE user_id=? AND workspace_id=? ORDER BY covers_seq DESC LIMIT 1`, userID, workspaceID).Scan(&n, &h, &b)
	if err == sql.ErrNoRows {
		return 0, "", nil, false, nil
	}
	if err != nil {
		return 0, "", nil, false, fmt.Errorf("blob sync: get snapshot: %w", err)
	}
	return n, h, b, true, nil
}

func (s *Store) getBlobKeyring(ctx context.Context, userID, workspaceID string) (int64, []byte, bool, error) {
	var v int64
	var b []byte
	err := s.db.QueryRowContext(ctx, `SELECT version,blob FROM keyring WHERE user_id=? AND workspace_id=?`, userID, workspaceID).Scan(&v, &b)
	if err == sql.ErrNoRows {
		return 0, nil, false, nil
	}
	if err != nil {
		return 0, nil, false, fmt.Errorf("blob sync: get keyring: %w", err)
	}
	return v, b, true, nil
}

func (s *Store) putBlobKeyring(ctx context.Context, userID, workspaceID string, expected int64, blob []byte) (int64, bool, error) {
	conn, err := s.db.Conn(ctx)
	if err != nil {
		return 0, false, fmt.Errorf("blob sync: acquire keyring connection: %w", err)
	}
	defer conn.Close()
	if _, err := conn.ExecContext(ctx, `BEGIN IMMEDIATE`); err != nil {
		return 0, false, fmt.Errorf("blob sync: begin keyring: %w", err)
	}
	committed := false
	defer func() {
		if !committed {
			_, _ = conn.ExecContext(context.Background(), `ROLLBACK`)
		}
	}()
	var current int64
	err = conn.QueryRowContext(ctx, `SELECT version FROM keyring WHERE user_id=? AND workspace_id=?`, userID, workspaceID).Scan(&current)
	if err != nil && err != sql.ErrNoRows {
		return 0, false, fmt.Errorf("blob sync: read keyring version: %w", err)
	}
	if err == sql.ErrNoRows {
		current = 0
	}
	if current != expected {
		return current, false, nil
	}
	next := current + 1
	if current == 0 {
		_, err = conn.ExecContext(ctx, `INSERT INTO keyring(user_id,workspace_id,version,blob) VALUES(?,?,?,?)`, userID, workspaceID, next, blob)
	} else {
		_, err = conn.ExecContext(ctx, `UPDATE keyring SET version=?,blob=? WHERE user_id=? AND workspace_id=? AND version=?`, next, blob, userID, workspaceID, current)
	}
	if err != nil {
		return 0, false, fmt.Errorf("blob sync: update keyring: %w", err)
	}
	if _, err := conn.ExecContext(ctx, `COMMIT`); err != nil {
		return 0, false, fmt.Errorf("blob sync: commit keyring: %w", err)
	}
	committed = true
	return next, true, nil
}

// deleteBlobWorkspace deletes everything that a workspace has here. What stays is its number and that it is
// deleted, so that the other devices hear of it and cannot send it again.
func (s *Store) deleteBlobWorkspace(ctx context.Context, userID, workspaceID string, now time.Time) (bool, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return false, fmt.Errorf("blob sync: begin delete workspace: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	res, err := tx.ExecContext(ctx, `UPDATE ws_head SET deleted_at=? WHERE user_id=? AND workspace_id=? AND deleted_at=''`, formatSortableTime(now), userID, workspaceID)
	if err != nil {
		return false, fmt.Errorf("blob sync: tombstone workspace: %w", err)
	}
	n, err := res.RowsAffected()
	if err != nil || n == 0 {
		return false, err
	}
	for _, table := range sealedContent {
		if _, err := tx.ExecContext(ctx, `DELETE FROM `+table+` WHERE user_id=? AND workspace_id=?`, userID, workspaceID); err != nil {
			return false, fmt.Errorf("blob sync: delete %s of workspace: %w", table, err)
		}
	}
	if _, err := tx.ExecContext(ctx, `UPDATE workspaces SET label=X'' WHERE user_id=? AND id=?`, userID, workspaceID); err != nil {
		return false, fmt.Errorf("blob sync: delete the name of workspace: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return false, fmt.Errorf("blob sync: commit delete workspace: %w", err)
	}
	return true, nil
}

// sealedContent are the tables with what devices have sent of a workspace.
var sealedContent = []string{"change_log", "change_hash", "ws_snapshot", "keyring"}

// migrateTo26 deletes what is still there of workspaces that were deleted before that deleted their contents.
func (s *Store) migrateTo26() error {
	for _, table := range sealedContent {
		if _, err := s.db.Exec(`DELETE FROM ` + table + ` WHERE EXISTS (SELECT 1 FROM ws_head h
  WHERE h.user_id=` + table + `.user_id AND h.workspace_id=` + table + `.workspace_id AND h.deleted_at<>'')`); err != nil {
			return fmt.Errorf("server store: migrate v26 %s: %w", table, err)
		}
	}
	return nil
}

func (s *Store) sweepPairingRelay(ctx context.Context, now time.Time) error {
	if _, err := s.db.ExecContext(ctx, `DELETE FROM pairing_relay WHERE expires_at<=?`, formatSortableTime(now)); err != nil {
		return fmt.Errorf("blob sync: sweep pairings: %w", err)
	}
	return nil
}
