// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package server

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/monstercameron/CashFlux/internal/backendrpc"
	"github.com/monstercameron/CashFlux/internal/cryptobox"
	"github.com/monstercameron/CashFlux/internal/syncrpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

// migrateTo27 adds the number of the change that a household was last sealed anew with, see resealWorkspace.
func (s *Store) migrateTo27() error {
	has, err := s.columnExists("ws_head", "sealed_since")
	if err != nil {
		return fmt.Errorf("server store: migrate v27 inspect ws_head: %w", err)
	}
	if has {
		return nil
	}
	if _, err := s.db.Exec(`ALTER TABLE ws_head ADD COLUMN sealed_since INTEGER NOT NULL DEFAULT 0`); err != nil {
		return fmt.Errorf("server store: migrate v27 add sealed_since: %w", err)
	}
	return nil
}

// ResealWorkspace puts a household that a device has sealed with another passcode in the place of everything
// that is there: the changes keep their numbers, and the copies, the changes that are not handed in and the
// name go. From then on the server only takes changes of devices that have seen the new seal.
// formal/sync/Reseal.tla has the whole sequence.
func (s *BlobSyncService) ResealWorkspace(ctx context.Context, req backendrpc.ResealWorkspaceRequest) (backendrpc.ResealWorkspaceResponse, error) {
	u, err := s.caller(ctx)
	if err != nil {
		return backendrpc.ResealWorkspaceResponse{}, err
	}
	if err := s.requireWriter(u.ID); err != nil {
		return backendrpc.ResealWorkspaceResponse{}, err
	}
	req.Workspace, req.Mark.ChangeID, req.Mark.DeviceID = strings.TrimSpace(req.Workspace), strings.TrimSpace(req.Mark.ChangeID), strings.TrimSpace(req.Mark.DeviceID)
	if err := s.checkReseal(req); err != nil {
		return backendrpc.ResealWorkspaceResponse{}, err
	}
	out, err := s.store.resealWorkspace(ctx, u.ID, req, time.Now().UTC())
	if err != nil {
		return backendrpc.ResealWorkspaceResponse{}, mapBlobSyncError(err)
	}
	if !out.Stale {
		s.notifyWatchers(u.ID, req.Workspace, out.Head)
	}
	return out, nil
}

func (s *BlobSyncService) checkReseal(req backendrpc.ResealWorkspaceRequest) error {
	if req.Workspace == "" || req.Mark.ChangeID == "" || req.Mark.DeviceID == "" || req.Head <= 0 {
		return status.Error(codes.InvalidArgument, "workspace, mark and a positive head are required")
	}
	for i, change := range req.Changes {
		if change.Seq != req.Head-int64(len(req.Changes)-1-i) {
			return status.Error(codes.InvalidArgument, "the changes must be the last ones, in order")
		}
	}
	if int64(len(req.Snapshot)) > s.snapshotLimit() || int64(len(req.Label)) > syncrpc.MaxWorkspaceLabelBytes {
		return status.Error(codes.ResourceExhausted, "the household exceeds the configured size limit")
	}
	for _, blob := range append([][]byte{req.Snapshot, req.Mark.Blob, req.Label}, blobsOf(req.Changes)...) {
		if !cryptobox.IsSealed(blob) {
			return status.Error(codes.InvalidArgument, "everything must be sealed")
		}
	}
	return nil
}

func blobsOf(changes []backendrpc.BlobChange) [][]byte {
	out := make([][]byte, len(changes))
	for i, change := range changes {
		out[i] = change.Blob
	}
	return out
}

// resealWorkspace does it all or nothing. A device that did not get the answer asks again with the same mark,
// and then nothing changes.
func (s *Store) resealWorkspace(ctx context.Context, userID string, req backendrpc.ResealWorkspaceRequest, now time.Time) (backendrpc.ResealWorkspaceResponse, error) {
	var out backendrpc.ResealWorkspaceResponse
	err := s.immediate(ctx, func(conn *sql.Conn) error {
		var deleted string
		err := conn.QueryRowContext(ctx, `SELECT next_seq-1,head_hash,deleted_at FROM ws_head WHERE user_id=? AND workspace_id=?`, userID, req.Workspace).Scan(&out.Head, &out.HeadHash, &deleted)
		switch {
		case errors.Is(err, sql.ErrNoRows):
			return errHeadChanged
		case err != nil:
			return fmt.Errorf("blob sync: read the head: %w", err)
		case deleted != "":
			return errWorkspaceDeleted
		}
		var done int
		if err := conn.QueryRowContext(ctx, `SELECT COUNT(*) FROM change_log WHERE user_id=? AND workspace_id=? AND change_id=?`, userID, req.Workspace, req.Mark.ChangeID).Scan(&done); err != nil {
			return fmt.Errorf("blob sync: look for the mark: %w", err)
		}
		if done > 0 {
			return nil
		}
		if out.Head != req.Head || out.HeadHash != req.HeadHash {
			return errHeadChanged
		}
		out.Head, out.HeadHash, err = replaceSealed(ctx, conn, userID, req, now)
		return err
	})
	if errors.Is(err, errHeadChanged) {
		return backendrpc.ResealWorkspaceResponse{Stale: true}, nil
	}
	if err != nil {
		return backendrpc.ResealWorkspaceResponse{}, err
	}
	// The file has the pages of before until they are written back from the write-ahead log. Whatever is in use
	// now is left to the next time.
	_, _ = s.db.ExecContext(ctx, `PRAGMA wal_checkpoint(PASSIVE)`)
	return out, nil
}

// replaceSealed replaces the changes, copies and name of a workspace and adds the mark, which is the first
// change that needs the new passcode. It returns the new head.
func replaceSealed(ctx context.Context, conn *sql.Conn, userID string, req backendrpc.ResealWorkspaceRequest, now time.Time) (int64, string, error) {
	ws, kept := req.Workspace, req.Head-int64(len(req.Changes))
	exec := func(what, query string, args ...any) error {
		if _, err := conn.ExecContext(ctx, query, args...); err != nil {
			return fmt.Errorf("%s: %w", what, err)
		}
		return nil
	}
	mark, at := req.Head+1, formatSortableTime(now)
	hash := computeChainHash(req.HeadHash, mark, req.Mark.ChangeID, req.Mark.Blob)
	err := errors.Join(
		exec("keep the hashes", `INSERT OR REPLACE INTO change_hash(user_id,workspace_id,seq,chain_hash) SELECT user_id,workspace_id,seq,chain_hash FROM change_log WHERE user_id=? AND workspace_id=? AND seq<=? AND chain_hash<>''`, userID, ws, kept),
		exec("delete the changes", `DELETE FROM change_log WHERE user_id=? AND workspace_id=? AND seq<=?`, userID, ws, kept),
		exec("delete the copies", `DELETE FROM ws_snapshot WHERE user_id=? AND workspace_id=?`, userID, ws),
		exec("delete the keys", `DELETE FROM keyring WHERE user_id=? AND workspace_id=?`, userID, ws),
		exec("add the copy", `INSERT INTO ws_snapshot(user_id,workspace_id,covers_seq,covers_hash,created_at,blob) VALUES(?,?,?,?,?,?)`, userID, ws, req.Head, req.HeadHash, at, req.Snapshot),
		exec("add the mark", `INSERT INTO change_log(user_id,workspace_id,seq,change_id,device_id,size,created_at,blob,chain_hash) VALUES(?,?,?,?,?,?,?,?,?)`, userID, ws, mark, req.Mark.ChangeID, req.Mark.DeviceID, len(req.Mark.Blob), at, req.Mark.Blob, hash),
		exec("move the head", `UPDATE ws_head SET next_seq=?,head_hash=?,sealed_since=? WHERE user_id=? AND workspace_id=?`, mark+1, hash, mark, userID, ws),
		exec("replace the name", `UPDATE workspaces SET name='',color='',label=?,device_id=?,updated_at=? WHERE user_id=? AND id=?`, req.Label, req.Mark.DeviceID, formatTime(now), userID, ws),
	)
	if err != nil {
		return 0, "", err
	}
	for _, change := range req.Changes {
		res, err := conn.ExecContext(ctx, `UPDATE change_log SET blob=?,size=? WHERE user_id=? AND workspace_id=? AND seq=?`, change.Blob, len(change.Blob), userID, ws, change.Seq)
		if err != nil {
			return 0, "", fmt.Errorf("replace change %d: %w", change.Seq, err)
		}
		if n, err := res.RowsAffected(); err != nil {
			return 0, "", fmt.Errorf("replace change %d: %w", change.Seq, err)
		} else if n == 0 {
			return 0, "", errHeadChanged // it was tidied away since the device read it
		}
	}
	return mark, hash, nil
}

// immediate runs do in a transaction that has the write lock from the start. An error undoes everything.
func (s *Store) immediate(ctx context.Context, do func(*sql.Conn) error) (err error) {
	conn, err := s.db.Conn(ctx)
	if err != nil {
		return fmt.Errorf("blob sync: acquire connection: %w", err)
	}
	defer func() { _ = conn.Close() }()
	if _, err := conn.ExecContext(ctx, `BEGIN IMMEDIATE`); err != nil {
		return fmt.Errorf("blob sync: begin: %w", err)
	}
	defer func() {
		if err != nil {
			_, _ = conn.ExecContext(context.WithoutCancel(ctx), `ROLLBACK`)
		}
	}()
	if err := do(conn); err != nil {
		return err
	}
	if _, err := conn.ExecContext(ctx, `COMMIT`); err != nil {
		return fmt.Errorf("blob sync: commit: %w", err)
	}
	return nil
}

// unseenSeal says whether a device that knows the household up to seen has not read the mark of the present
// seal. What it sends could be sealed with the passcode of before, and no other device could read that.
func unseenSeal(ctx context.Context, conn rowQuerier, userID, workspaceID string, seen ...*int64) (bool, error) {
	var since int64
	if err := conn.QueryRowContext(ctx, `SELECT sealed_since FROM ws_head WHERE user_id=? AND workspace_id=?`, userID, workspaceID).Scan(&since); errors.Is(err, sql.ErrNoRows) {
		return false, nil
	} else if err != nil {
		return false, fmt.Errorf("blob sync: read the seal: %w", err)
	}
	known := int64(0)
	for _, at := range seen {
		if at != nil {
			known = max(known, *at)
		}
	}
	return known < since, nil
}
