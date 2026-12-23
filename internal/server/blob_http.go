// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package server

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"net/http"
	"path/filepath"
	"strconv"
	"strings"
)

const blobWorkspaceHeader = "X-CashFlux-Workspace-ID"
const storageWarningHeader = "X-CashFlux-Storage-Warning"

type BlobResponse struct {
	Hash string `json:"hash"`
	Size int64  `json:"size"`
	Mime string `json:"mime"`
}

func handlePutBlob(cfg Config, store *Store) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		user, ok := authorizedBlobRequest(w, r, cfg, store)
		if !ok {
			return
		}
		if role, err := store.UserRole(user.ID); err != nil {
			writeErrorJSON(w, ErrorReasonInternal, "account role check failed")
			return
		} else if role == RoleViewer {
			writeErrorJSON(w, ErrorReasonPermissionDenied, "viewer role is read-only")
			return
		}
		hash := r.PathValue("hash")
		if !validBlobHash(hash) {
			writeErrorJSON(w, ErrorReasonInvalidArgument, "invalid blob hash")
			return
		}
		workspaceID, ok := authorizedBlobWorkspace(w, r, store, user, hash, false)
		if !ok {
			return
		}
		reader := r.Body
		if cfg.BlobMaxBytes > 0 {
			reader = http.MaxBytesReader(w, r.Body, cfg.BlobMaxBytes)
		}
		data, err := io.ReadAll(reader)
		if err != nil {
			writeErrorJSON(w, ErrorReasonPayloadTooLarge, "blob is too large")
			return
		}
		sum := sha256.Sum256(data)
		if hex.EncodeToString(sum[:]) != hash {
			writeErrorJSON(w, ErrorReasonInvalidArgument, "blob hash mismatch")
			return
		}
		mime, ok := safeBlobMIME(w, r.Header.Get("Content-Type"), data)
		if !ok {
			return
		}
		if !withinStorageQuota(w, store, user.ID, hash, int64(len(data)), cfg) {
			return
		}
		ctx, cancel := blobIOContext(r.Context(), cfg)
		defer cancel()
		blob, err := store.PutLinkedBlobContext(ctx, blobRoot(cfg), data, mime, "", cfg.BlobMaxBytes, user.ID, workspaceID)
		if err != nil {
			writeErrorJSON(w, ErrorReasonInternal, "blob write failed")
			return
		}
		if cfg.Metrics != nil {
			cfg.Metrics.ObserveBlobStored(blob.Size)
		}
		auditFromRequest(r, store, user, "blob.put", "blob", blob.Hash)
		writeJSON(w, BlobResponse{Hash: blob.Hash, Size: blob.Size, Mime: blob.Mime})
	}
}

func withinStorageQuota(w http.ResponseWriter, store *Store, userID, hash string, size int64, cfg Config) bool {
	limit := storageLimitForUser(store, userID, cfg)
	if limit <= 0 && cfg.StorageWarnBytes <= 0 {
		return true
	}
	linked, err := store.UserBlobLinked(userID, hash)
	if err != nil {
		writeErrorJSON(w, ErrorReasonInternal, "storage quota check failed")
		return false
	}
	if linked {
		return true
	}
	current, err := store.UserBlobBytes(userID)
	if err != nil {
		writeErrorJSON(w, ErrorReasonInternal, "storage quota check failed")
		return false
	}
	next := current + size
	if limit > 0 && next > limit {
		writeErrorJSON(w, ErrorReasonResourceExhausted, "storage quota exceeded")
		return false
	}
	if cfg.StorageWarnBytes > 0 && next >= cfg.StorageWarnBytes {
		w.Header().Set(storageWarningHeader, "storage quota warning")
	}
	return true
}

// storageLimitForUser resolves the storage quota that actually applies to
// userID: the per-plan override for their current subscription plan
// (Config.StorageLimitForPlan / StoragePlanBytesOverride, TODOS.md C439)
// when billing is enabled and a subscription is on record, falling back to
// the flat global Config.StorageMaxBytes for self-host deployments (billing
// disabled) or a caller with no subscription row. Both storage-quota gates —
// this file's withinStorageQuota (REST) and blobservice.go's
// blobWithinStorageQuota (gRPC BlobService) — consult this single function,
// so a per-plan override is actually enforced everywhere it is already
// reported (accountservice.go's GetEntitlement and admin_manage.go's admin
// view both surface StorageLimitForPlan's number as if it were the real cap).
func storageLimitForUser(store *Store, userID string, cfg Config) int64 {
	if !cfg.Billing || store == nil {
		return cfg.StorageMaxBytes
	}
	sub, ok, err := store.GetSubscription(userID)
	if err != nil || !ok {
		return cfg.StorageMaxBytes
	}
	return cfg.StorageLimitForPlan(sub.Plan)
}

func handleGetBlob(cfg Config, store *Store) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		user, ok := authorizedBlobRequest(w, r, cfg, store)
		if !ok {
			return
		}
		if _, ok := authorizedBlobWorkspace(w, r, store, user, r.PathValue("hash"), true); !ok {
			return
		}
		blob, data, ok := readHTTPBlob(w, r, cfg, store)
		if !ok {
			return
		}
		writeBlobHeaders(w, blob)
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(data)
		if cfg.Metrics != nil {
			cfg.Metrics.ObserveBlobTransferred(blob.Size)
		}
	}
}

func handleHeadBlob(cfg Config, store *Store) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		user, ok := authorizedBlobRequest(w, r, cfg, store)
		if !ok {
			return
		}
		if _, ok := authorizedBlobWorkspace(w, r, store, user, r.PathValue("hash"), true); !ok {
			return
		}
		blob, _, ok := readHTTPBlob(w, r, cfg, store)
		if !ok {
			return
		}
		writeBlobHeaders(w, blob)
		w.WriteHeader(http.StatusOK)
	}
}

func authorizedBlobRequest(w http.ResponseWriter, r *http.Request, cfg Config, store *Store) (AuthUser, bool) {
	if !writeCORS(w, r, cfg) {
		writeErrorJSON(w, ErrorReasonPermissionDenied, "origin not allowed")
		return AuthUser{}, false
	}
	if store == nil {
		writeErrorJSON(w, ErrorReasonFailedPrecondition, "store is not configured")
		return AuthUser{}, false
	}
	user, ok := httpBearerUser(r, cfg, store)
	if !ok {
		writeErrorJSON(w, ErrorReasonUnauthenticated, "missing bearer token")
		return AuthUser{}, false
	}
	active, err := IsCloudActive(r.Context(), cfg, store, user)
	if err != nil {
		writeErrorJSON(w, ErrorReasonInternal, "entitlement lookup failed")
		return AuthUser{}, false
	}
	if !active {
		writeErrorJSON(w, ErrorReasonPermissionDenied, "cloud entitlement is inactive")
		return AuthUser{}, false
	}
	SetLogScope(r.Context(), LogScope{UserID: user.ID})
	return user, true
}

func authorizedBlobWorkspace(w http.ResponseWriter, r *http.Request, store *Store, user AuthUser, hash string, requireLink bool) (string, bool) {
	workspaceID := strings.TrimSpace(r.URL.Query().Get("workspaceId"))
	if workspaceID == "" {
		workspaceID = strings.TrimSpace(r.Header.Get(blobWorkspaceHeader))
	}
	if workspaceID == "" {
		writeErrorJSON(w, ErrorReasonInvalidArgument, "workspace id is required")
		return "", false
	}
	if !validBlobHash(hash) {
		writeErrorJSON(w, ErrorReasonInvalidArgument, "invalid blob hash")
		return "", false
	}
	SetLogScope(r.Context(), LogScope{WorkspaceID: workspaceID})
	ws, ok, err := store.GetWorkspace(user.ID, workspaceID)
	if err != nil {
		writeErrorJSON(w, ErrorReasonInternal, "workspace lookup failed")
		return "", false
	} else if !ok {
		writeErrorJSON(w, ErrorReasonNotFound, "workspace not found")
		return "", false
	}
	// A request without a link is an upload, which a deleted workspace takes no more.
	if !requireLink && ws.Deleted {
		writeErrorJSON(w, ErrorReasonFailedPrecondition, "workspace has been deleted")
		return "", false
	}
	if requireLink {
		linked, err := store.UserWorkspaceBlob(user.ID, workspaceID, hash)
		if err != nil {
			writeErrorJSON(w, ErrorReasonInternal, "blob link lookup failed")
			return "", false
		}
		if !linked {
			writeErrorJSON(w, ErrorReasonNotFound, "blob not found")
			return "", false
		}
	}
	return workspaceID, true
}

func readHTTPBlob(w http.ResponseWriter, r *http.Request, cfg Config, store *Store) (Blob, []byte, bool) {
	hash := r.PathValue("hash")
	if !validBlobHash(hash) {
		writeErrorJSON(w, ErrorReasonInvalidArgument, "invalid blob hash")
		return Blob{}, nil, false
	}
	blob, ok, err := store.GetBlob(hash)
	if err != nil {
		writeErrorJSON(w, ErrorReasonInternal, "blob lookup failed")
		return Blob{}, nil, false
	}
	if !ok {
		writeErrorJSON(w, ErrorReasonNotFound, "blob not found")
		return Blob{}, nil, false
	}
	ctx, cancel := blobIOContext(r.Context(), cfg)
	defer cancel()
	data, err := store.ReadBlobContext(ctx, blobRoot(cfg), hash)
	if err != nil {
		writeErrorJSON(w, ErrorReasonInternal, "blob read failed")
		return Blob{}, nil, false
	}
	return blob, data, true
}

func blobIOContext(parent context.Context, cfg Config) (context.Context, context.CancelFunc) {
	if cfg.BlobIOTimeout <= 0 {
		return context.WithCancel(parent)
	}
	return context.WithTimeout(parent, cfg.BlobIOTimeout)
}

func writeBlobHeaders(w http.ResponseWriter, blob Blob) {
	w.Header().Set("Content-Type", blob.Mime)
	w.Header().Set("Content-Length", strconv.FormatInt(blob.Size, 10))
	w.Header().Set("Cache-Control", "private, no-store")
	w.Header().Set("Content-Disposition", "attachment")
	w.Header().Set("ETag", `"`+blob.Hash+`"`)
}

func safeBlobMIME(w http.ResponseWriter, declared string, data []byte) (string, bool) {
	declared = strings.ToLower(strings.TrimSpace(strings.Split(declared, ";")[0]))
	if declared != "" && forbiddenBlobMIME(declared) {
		writeErrorJSON(w, ErrorReasonUnsupportedMedia, "blob content type is not allowed")
		return "", false
	}
	sniffed := strings.ToLower(strings.TrimSpace(strings.Split(http.DetectContentType(data), ";")[0]))
	if forbiddenBlobMIME(sniffed) {
		writeErrorJSON(w, ErrorReasonUnsupportedMedia, "blob content type is not allowed")
		return "", false
	}
	if declared != "" && declared != "application/octet-stream" {
		return declared, true
	}
	if sniffed == "" {
		return "application/octet-stream", true
	}
	return sniffed, true
}

func forbiddenBlobMIME(mime string) bool {
	switch mime {
	case "text/html", "application/xhtml+xml", "image/svg+xml":
		return true
	default:
		return false
	}
}

func blobRoot(cfg Config) string {
	return filepath.Join(cfg.DataDir, "blobs")
}

func validBlobHash(hash string) bool {
	if len(hash) != sha256.Size*2 {
		return false
	}
	for _, c := range hash {
		switch {
		case c >= '0' && c <= '9', c >= 'a' && c <= 'f':
		default:
			return false
		}
	}
	return true
}
