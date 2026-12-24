// SPDX-License-Identifier: MIT

//go:build js && wasm

package app

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/monstercameron/CashFlux/internal/appstate"
	"github.com/monstercameron/CashFlux/internal/browserstore"
	"github.com/monstercameron/CashFlux/internal/conflictcheckpoint"
	"github.com/monstercameron/CashFlux/internal/id"
	"github.com/monstercameron/CashFlux/internal/syncengine"
)

const v2ArchiveIndexPrefix = "cashflux:v2:archive-index:"
const v2ArchiveDataPrefix = "cashflux:v2:archive-data:"

type v2ArchiveMeta struct {
	ID string    `json:"id"`
	At time.Time `json:"at"`
}

type v2ConflictArchive struct {
	Scope         conflictcheckpoint.Scope `json:"scope"`
	ID            string                   `json:"id"`
	Local         json.RawMessage          `json:"local"`
	ServerPreview json.RawMessage          `json:"serverPreview"`
}

var v2ArchiveCommit = browserstore.SetSecureBatch

func v2ArchiveScopeKey(prefix string, scope conflictcheckpoint.Scope) string {
	parts, _ := json.Marshal([]string{scope.ServerID, scope.AccountID, scope.WorkspaceID})
	return fmt.Sprintf("%s%x", prefix, sha256.Sum256(parts))
}

func v2ArchiveIndex(scope conflictcheckpoint.Scope) ([]v2ArchiveMeta, string, error) {
	raw := lsGet(v2ArchiveScopeKey(v2ArchiveIndexPrefix, scope))
	if raw == "" {
		return nil, raw, nil
	}
	var items []v2ArchiveMeta
	if err := json.Unmarshal([]byte(raw), &items); err != nil || items == nil {
		return nil, raw, errors.New("saved conflict archive index is unreadable")
	}
	return items, raw, nil
}

// preserveV2Conflict stores a complete local copy and a server conflict preview
// together, encrypted and atomically indexed, before client-first publication.
// The preview may combine server changes with local data if no server snapshot
// exists; it is deliberately labeled a preview in the recovery UI.
func preserveV2Conflict(ctx context.Context, conflict syncengine.StoredConflict, localJSON []byte) error {
	scope := conflict.Checkpoint.Scope
	current, ok := currentV2Scope()
	app := appstate.Default
	if !ok || !current.Same(scope) || app == nil || tabSuperseded() {
		return errors.New("workspace changed before conflict protection")
	}
	owner := datasetOwner()
	if owner.ServerID != scope.ServerID || owner.UserID != scope.AccountID {
		return errors.New("client ownership must be verified before resolving this conflict")
	}
	localComplete, err := app.CompleteArtifactSnapshotWithResolver(localJSON, syncArtifactResolver(ctx, app, scope))
	if err != nil {
		return fmt.Errorf("local copy is missing an attachment: %w", err)
	}
	localComplete, err = cleanArchiveCopy(localComplete)
	if err != nil {
		return err
	}
	serverPreview, err := cleanArchiveCopy(conflict.ServerJSON)
	if err != nil {
		return err
	}
	if err := saveV2ConflictArchive(ctx, scope, localComplete, serverPreview); err != nil {
		return err
	}
	current, ok = currentV2Scope()
	if !ok || !current.Same(scope) || appstate.Default != app || tabSuperseded() {
		return errors.New("workspace changed after conflict protection")
	}
	return nil
}

func saveV2ConflictArchive(ctx context.Context, scope conflictcheckpoint.Scope, localComplete, serverPreview []byte) error {
	if scope.Validate() != nil || !json.Valid(localComplete) || !json.Valid(serverPreview) {
		return errors.New("conflict copies are invalid")
	}
	items, previous, err := v2ArchiveIndex(scope)
	if err != nil {
		return err
	}
	archiveID := id.New()
	dataKey := v2ArchiveScopeKey(v2ArchiveDataPrefix, scope) + ":" + archiveID
	archive, err := json.Marshal(v2ConflictArchive{Scope: scope, ID: archiveID, Local: localComplete, ServerPreview: serverPreview})
	if err != nil {
		return err
	}
	items = append(items, v2ArchiveMeta{ID: archiveID, At: time.Now()})
	index, err := json.Marshal(items)
	if err != nil {
		return err
	}
	indexKey := v2ArchiveScopeKey(v2ArchiveIndexPrefix, scope)
	done := make(chan error, 1)
	v2ArchiveCommit(map[string]string{dataKey: string(archive), indexKey: string(index)}, map[string]string{indexKey: previous}, func(err error) { done <- err })
	select {
	case err := <-done:
		if err != nil {
			return fmt.Errorf("save encrypted conflict copies: %w", err)
		}
	case <-ctx.Done():
		return ctx.Err()
	}
	return nil
}

func cleanArchiveCopy(raw []byte) ([]byte, error) {
	return appstate.DatasetForFile(raw)
}

// loadV2ArchiveDownload reads a saved conflict archive copy for scope and strips
// any device-local values that earlier versions may have kept.
func loadV2ArchiveDownload(scope conflictcheckpoint.Scope, archiveID string, server bool) (string, []byte, bool) {
	raw := lsGet(v2ArchiveScopeKey(v2ArchiveDataPrefix, scope) + ":" + archiveID)
	var archived v2ConflictArchive
	if err := json.Unmarshal([]byte(raw), &archived); err != nil || !archived.Scope.Same(scope) || archived.ID != archiveID {
		return "", nil, false
	}
	name, content := "cashflux-local-copy.json", archived.Local
	if server {
		name, content = "cashflux-server-preview.json", archived.ServerPreview
	}
	if len(content) == 0 || !json.Valid(content) {
		return "", nil, false
	}
	// Earlier versions kept more in the copies than a file may have.
	clean, err := cleanArchiveCopy(content)
	if err != nil {
		return "", nil, false
	}
	return name, clean, true
}
