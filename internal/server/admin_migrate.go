// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package server

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/monstercameron/CashFlux/internal/datasetmerge"
)

// The operator-facing half of the migration workflow (TODOS.md C699).
//
// Every route here is preview-first and audited. The preview is a separate call
// rather than a field on the commit response because the operator has to be able
// to READ the consequences and then decide — a preview returned alongside the
// thing it was previewing would be a receipt, not a decision point.

// adminMigratePreviewRequest asks what a migration would do.
type adminMigratePreviewRequest struct {
	Mode              string `json:"mode"`
	SourceUserID      string `json:"sourceUserId"`
	TargetUserID      string `json:"targetUserId"`
	WorkspaceID       string `json:"workspaceId"`
	TargetWorkspaceID string `json:"targetWorkspaceId,omitempty"`
	// Policy decides same-id disagreements on a merge (C695's "conflict
	// policy"). It is required of the caller rather than defaulted silently,
	// because which copy is authoritative is exactly the thing the server cannot
	// know — see datasetmerge. An unset value takes the conservative side.
	Policy string `json:"policy,omitempty"`
}

// adminMigrateCommitRequest performs one. Confirm must carry the workspace id
// the operator believes they are moving: a mistyped or stale id fails the check
// instead of migrating something else. It is deliberately not a boolean —
// "confirm: true" is a checkbox, and a checkbox does not prove the operator read
// which workspace they were looking at.
type adminMigrateCommitRequest struct {
	adminMigratePreviewRequest
	Confirm string `json:"confirm"`
}

func decodeJSONBody(w http.ResponseWriter, r *http.Request, dst any) bool {
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<16)).Decode(dst); err != nil {
		writeErrorJSON(w, ErrorReasonInvalidArgument, "invalid request body")
		return false
	}
	return true
}

// handleAdminMigratePreview serves POST /v1/admin/migrations/preview.
func handleAdminMigratePreview(cfg Config, store *Store) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		admin, ok := adminAuthorize(cfg, store, w, r, "admin.migration.preview", "workspace")
		if !ok {
			return
		}
		var req adminMigratePreviewRequest
		if !decodeJSONBody(w, r, &req) {
			return
		}
		preview, aerr := previewAdminMigrationOp(r.Context(), r, cfg, store, admin, req)
		if aerr != nil {
			aerr.writeHTTP(w)
			return
		}
		writeJSON(w, preview)
	}
}

// parseMigrationMode resolves the requested mode, rejecting anything it does not
// recognise.
//
// It used to fall through to a transfer for ANY unrecognised string. A typo or a
// client bug sending "Replace" therefore ran the wrong operation — moving the
// source's whole workspace to the target account instead of overwriting the
// target's data — and the audit line was built from the raw string, so the
// record could name an operation that never happened. Found by adversarial
// review, 2026-08-17. An empty mode still means transfer, which is a stated
// default rather than a guess.
func parseMigrationMode(raw string) (MigrationMode, bool) {
	switch MigrationMode(strings.TrimSpace(raw)) {
	case MigrateReplace:
		return MigrateReplace, true
	case MigrateMerge:
		return MigrateMerge, true
	case MigrateTransfer, "":
		return MigrateTransfer, true
	}
	return "", false
}

// parseMergePolicy resolves the conflict policy, defaulting to the side that
// changes least. Anything unrecognised is refused rather than defaulted: a
// mistyped policy silently becoming "keep the target" would quietly discard the
// incoming records an operator was trying to bring in.
func parseMergePolicy(raw string) (datasetmerge.Policy, bool) {
	switch datasetmerge.Policy(strings.TrimSpace(raw)) {
	case datasetmerge.PreferSource:
		return datasetmerge.PreferSource, true
	case datasetmerge.PreferTarget, "":
		return datasetmerge.PreferTarget, true
	}
	return "", false
}

func migrationPreview(store *Store, req adminMigratePreviewRequest) (MigrationPreview, error) {
	mode, ok := parseMigrationMode(req.Mode)
	if !ok {
		return blockPreview(MigrationPreview{Mode: MigrationMode(req.Mode)},
			fmt.Sprintf("%q is not a migration mode; use \"transfer\" or \"replace\"", req.Mode)), nil
	}
	switch mode {
	case MigrateReplace:
		return store.PreviewReplace(req.SourceUserID, req.WorkspaceID, req.TargetUserID, req.TargetWorkspaceID)
	case MigrateMerge:
		policy, ok := parseMergePolicy(req.Policy)
		if !ok {
			return blockPreview(MigrationPreview{Mode: MigrateMerge},
				fmt.Sprintf("%q is not a conflict policy; use \"prefer-target\" or \"prefer-source\"", req.Policy)), nil
		}
		return store.PreviewMerge(req.SourceUserID, req.WorkspaceID, req.TargetUserID, req.TargetWorkspaceID, policy)
	}
	return store.PreviewMigration(MigrateTransfer, req.SourceUserID, req.TargetUserID, req.WorkspaceID)
}

// handleAdminMigrateCommit serves POST /v1/admin/migrations/commit.
func handleAdminMigrateCommit(cfg Config, store *Store) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		admin, ok := adminAuthorize(cfg, store, w, r, "admin.migration.commit", "workspace")
		if !ok {
			return
		}
		var req adminMigrateCommitRequest
		if !decodeJSONBody(w, r, &req) {
			return
		}
		result, report, aerr := commitAdminMigrationOp(r.Context(), r, cfg, store, admin, req, time.Now().UTC())
		if aerr != nil {
			aerr.writeHTTP(w)
			return
		}
		if report != nil {
			writeJSON(w, adminMergeResponse{MigrationResult: result, Merge: *report})
			return
		}
		writeJSON(w, result)
	}
}

// adminMergeResponse reports a committed merge with the record counts, so the
// console can show what actually moved rather than just that it succeeded.
type adminMergeResponse struct {
	MigrationResult
	Merge datasetmerge.Report `json:"merge"`
}

// adminRollbackRequest names an archived version to restore.
type adminRollbackRequest struct {
	UserID      string `json:"userId"`
	WorkspaceID string `json:"workspaceId"`
	Version     int64  `json:"version"`
	Confirm     string `json:"confirm"`
}

// handleAdminMigrateRollback serves POST /v1/admin/migrations/rollback.
func handleAdminMigrateRollback(cfg Config, store *Store) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		admin, ok := adminAuthorize(cfg, store, w, r, "admin.migration.rollback", "workspace")
		if !ok {
			return
		}
		var req adminRollbackRequest
		if !decodeJSONBody(w, r, &req) {
			return
		}
		result, aerr := rollbackAdminMigrationOp(r.Context(), r, cfg, store, admin, req, time.Now().UTC())
		if aerr != nil {
			aerr.writeHTTP(w)
			return
		}
		writeJSON(w, result)
	}
}
