// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package server

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"math"
	"net/http"
	"strings"
	"time"

	"github.com/monstercameron/CashFlux/internal/backendrpc"
	"github.com/monstercameron/CashFlux/internal/cryptobox"
	"github.com/monstercameron/CashFlux/internal/syncrpc"
	"github.com/monstercameron/GoWebFrameWerks/rpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

// NeutralWorkspaceName is returned to old /grpc clients when a workspace has a
// sealed label and its readable name has been cleared.
const NeutralWorkspaceName = "Household"

// migrateTo23 adds the sealed workspace label column. Existing readable names
// remain until a client writes a sealed label, which blanks name and color in
// the same transaction.
func (s *Store) migrateTo23() error {
	tx, err := s.db.Begin()
	if err != nil {
		return fmt.Errorf("server store: migrate v23 begin: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	rows, err := tx.Query(`SELECT name FROM pragma_table_info('workspaces')`)
	if err != nil {
		return fmt.Errorf("server store: migrate v23 inspect workspaces: %w", err)
	}
	hasLabel := false
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			_ = rows.Close()
			return fmt.Errorf("server store: migrate v23 scan workspaces: %w", err)
		}
		if name == "label" {
			hasLabel = true
		}
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		return fmt.Errorf("server store: migrate v23 inspect workspaces: %w", err)
	}
	if err := rows.Close(); err != nil {
		return fmt.Errorf("server store: migrate v23 close workspaces inspection: %w", err)
	}
	if !hasLabel {
		if _, err := tx.Exec(`ALTER TABLE workspaces ADD COLUMN label BLOB NOT NULL DEFAULT X''`); err != nil {
			return fmt.Errorf("server store: migrate v23 add label: %w", err)
		}
	}
	if _, err := tx.Exec(`INSERT INTO schema_meta(id, version) VALUES(1, 23) ON CONFLICT(id) DO UPDATE SET version = excluded.version`); err != nil {
		return fmt.Errorf("server store: migrate v23 version: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("server store: migrate v23 commit: %w", err)
	}
	return nil
}

// PutSealedWorkspace stores a workspace's sealed label and blanks its readable
// name and color in the same transaction. It never bumps workspaces.version on
// an existing row (so old /grpc clients keep comparing against their dataset
// version) and refuses to write a workspace deleted in workspaces or ws_head.
func (s *Store) PutSealedWorkspace(userID, workspaceID, deviceID string, label []byte, updatedAt time.Time) (Workspace, error) {
	return s.putSealedLabel(userID, workspaceID, deviceID, label, math.MaxInt64, updatedAt)
}

// putSealedLabel is PutSealedWorkspace for a device that has read the changes up to seen, see unseenSeal.
func (s *Store) putSealedLabel(userID, workspaceID, deviceID string, label []byte, seen int64, updatedAt time.Time) (Workspace, error) {
	if strings.TrimSpace(userID) == "" || strings.TrimSpace(workspaceID) == "" {
		return Workspace{}, fmt.Errorf("server store: user id and workspace id are required")
	}
	if len(label) == 0 {
		return Workspace{}, fmt.Errorf("server store: sealed workspace label is required")
	}
	if updatedAt.IsZero() {
		updatedAt = time.Now().UTC()
	}
	updatedAt = updatedAt.UTC()
	defer s.observeDB("PutSealedWorkspace", time.Now())

	tx, err := s.db.Begin()
	if err != nil {
		return Workspace{}, fmt.Errorf("server store: begin put sealed workspace: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	var headDeleted string
	if err := tx.QueryRow(`SELECT deleted_at FROM ws_head WHERE user_id = ? AND workspace_id = ?`, userID, workspaceID).Scan(&headDeleted); err != nil && !errors.Is(err, sql.ErrNoRows) {
		return Workspace{}, fmt.Errorf("server store: read workspace head: %w", err)
	}
	if headDeleted != "" {
		return Workspace{}, errWorkspaceDeleted
	}
	if unseen, err := unseenSeal(context.Background(), tx, userID, workspaceID, &seen); err != nil {
		return Workspace{}, err
	} else if unseen {
		return Workspace{}, errSealedAnew
	}

	var version int64
	var sort, deleted int
	err = tx.QueryRow(`SELECT sort, version, deleted FROM workspaces WHERE user_id = ? AND id = ?`, userID, workspaceID).Scan(&sort, &version, &deleted)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		version = 1
		_, err = tx.Exec(`
INSERT INTO workspaces(id, user_id, name, color, sort, deleted, version, updated_at, device_id, label)
VALUES(?, ?, '', '', 0, 0, 1, ?, ?, ?)`,
			workspaceID, userID, formatTime(updatedAt), deviceID, label)
		if err != nil {
			return Workspace{}, fmt.Errorf("server store: insert sealed workspace: %w", err)
		}
	case err == nil:
		if deleted != 0 {
			return Workspace{}, errWorkspaceDeleted
		}
		_, err = tx.Exec(`
UPDATE workspaces
SET name = '', color = '', label = ?, updated_at = ?, device_id = ?
WHERE user_id = ? AND id = ? AND deleted = 0`,
			label, formatTime(updatedAt), deviceID, userID, workspaceID)
		if err != nil {
			return Workspace{}, fmt.Errorf("server store: update sealed workspace: %w", err)
		}
	default:
		return Workspace{}, fmt.Errorf("server store: read sealed workspace: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return Workspace{}, fmt.Errorf("server store: commit sealed workspace: %w", err)
	}
	return Workspace{
		ID:        workspaceID,
		UserID:    userID,
		Sort:      sort,
		Deleted:   false,
		Version:   version,
		UpdatedAt: updatedAt,
		DeviceID:  deviceID,
		Label:     append([]byte(nil), label...),
	}, nil
}

// ListWorkspaces returns the caller's workspaces with sealed labels. Legacy rows
// without a sealed label expose their prior readable name as OldName.
func (s *BlobSyncService) ListWorkspaces(ctx context.Context, req backendrpc.ListSealedWorkspacesRequest) (backendrpc.ListSealedWorkspacesResponse, error) {
	u, err := s.caller(ctx)
	if err != nil {
		return backendrpc.ListSealedWorkspacesResponse{}, err
	}
	workspaces, err := s.store.ListWorkspaces(u.ID, req.IncludeDeleted)
	if err != nil {
		return backendrpc.ListSealedWorkspacesResponse{}, fmt.Errorf("blob sync: list workspaces: %w", err)
	}
	out := make([]backendrpc.SealedWorkspace, 0, len(workspaces))
	for _, ws := range workspaces {
		out = append(out, sealedWorkspaceRPC(ws))
	}
	return backendrpc.ListSealedWorkspacesResponse{Workspaces: out}, nil
}

// PutWorkspace stores or updates a workspace with a sealed label only.
func (s *BlobSyncService) PutWorkspace(ctx context.Context, req backendrpc.PutSealedWorkspaceRequest) (backendrpc.PutSealedWorkspaceResponse, error) {
	u, err := s.caller(ctx)
	if err != nil {
		return backendrpc.PutSealedWorkspaceResponse{}, err
	}
	if err := s.requireWriter(u.ID); err != nil {
		return backendrpc.PutSealedWorkspaceResponse{}, err
	}
	wsID := strings.TrimSpace(req.ID)
	if wsID == "" {
		return backendrpc.PutSealedWorkspaceResponse{}, status.Error(codes.InvalidArgument, "workspace id is required")
	}
	if len(wsID) > maxNameBytes || len(req.DeviceID) > maxNameBytes {
		return backendrpc.PutSealedWorkspaceResponse{}, status.Error(codes.InvalidArgument, "an id is too long")
	}
	if len(req.Label) > int(syncrpc.MaxWorkspaceLabelBytes) {
		return backendrpc.PutSealedWorkspaceResponse{}, status.Error(codes.ResourceExhausted, "workspace label is too large")
	}
	if !cryptobox.IsSealed(req.Label) {
		return backendrpc.PutSealedWorkspaceResponse{}, status.Error(codes.InvalidArgument, "workspace label must be sealed")
	}
	if err := ensureUserRow(s.store, u); err != nil {
		return backendrpc.PutSealedWorkspaceResponse{}, err
	}
	stored, err := s.store.putSealedLabel(u.ID, wsID, req.DeviceID, req.Label, req.Seen, time.Now().UTC())
	if err != nil {
		if errors.Is(err, errWorkspaceDeleted) {
			return backendrpc.PutSealedWorkspaceResponse{}, status.Error(codes.FailedPrecondition, "workspace has been deleted")
		}
		if errors.Is(err, errSealedAnew) {
			return backendrpc.PutSealedWorkspaceResponse{}, mapBlobSyncError(errSealedAnew)
		}
		return backendrpc.PutSealedWorkspaceResponse{}, fmt.Errorf("blob sync: put workspace: %w", err)
	}
	auditFromContext(ctx, s.store, "workspace.put", "workspace", wsID)
	return backendrpc.PutSealedWorkspaceResponse{
		Accepted:  true,
		Workspace: sealedWorkspaceRPC(stored),
	}, nil
}

func sealedWorkspaceRPC(ws Workspace) backendrpc.SealedWorkspace {
	out := backendrpc.SealedWorkspace{
		ID:        ws.ID,
		Deleted:   ws.Deleted,
		Version:   ws.Version,
		UpdatedAt: formatRPCTime(ws.UpdatedAt),
		DeviceID:  ws.DeviceID,
	}
	if len(ws.Label) > 0 {
		out.Label = append([]byte(nil), ws.Label...)
	} else {
		out.OldName = ws.Name
	}
	return out
}

func validateWorkspaceLabel(label []byte) error {
	if len(label) > int(syncrpc.MaxWorkspaceLabelBytes) {
		return rpc.Error(http.StatusRequestEntityTooLarge, "resource_exhausted", "workspace label is too large")
	}
	if !cryptobox.IsSealed(label) {
		return rpc.Error(http.StatusBadRequest, syncrpc.CodeUnsealedData, "payload must be a sealed cryptobox envelope")
	}
	return nil
}
