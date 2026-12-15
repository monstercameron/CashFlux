// SPDX-License-Identifier: MIT

//go:build js && wasm

package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/monstercameron/CashFlux/internal/appstate"
	"github.com/monstercameron/CashFlux/internal/backendrpc"
	"github.com/monstercameron/CashFlux/internal/conflictcheckpoint"
	"github.com/monstercameron/CashFlux/internal/cryptobox"
	"github.com/monstercameron/CashFlux/internal/store"
	"github.com/monstercameron/CashFlux/internal/syncengine"
	"github.com/monstercameron/CashFlux/internal/uistate"
)

// Only an explicit Unimplemented response selects legacy uploads. A transient
// transport error must never authorize a second writer.
var legacyOnlyScope conflictcheckpoint.Scope

func deviceSyncEnabled() bool {
	scope, ok := currentV2Scope()
	return ok && datasetEncryptionActive() && !scope.Same(legacyOnlyScope)
}

func requireLiveScope(scope conflictcheckpoint.Scope) error {
	current, ok := currentV2Scope()
	if !ok || !scope.Same(current) || tabSuperseded() || appstate.Default == nil || datasetIsForeign() {
		return errors.New("sync paused because the active device or workspace changed")
	}
	return nil
}

// portableDeviceCopy normalizes the storage differences between a live SQLite
// export and a downloaded snapshot. File contents participate in the digest.
func portableDeviceCopy(ctx context.Context, scope conflictcheckpoint.Scope, raw []byte) ([]byte, error) {
	if err := requireLiveScope(scope); err != nil {
		return nil, err
	}
	app := appstate.Default
	completed, err := app.CompleteArtifactSnapshotWithResolver(raw, syncArtifactResolver(ctx, app, scope))
	if err != nil {
		return nil, err
	}
	if err := requireLiveScope(scope); err != nil {
		return nil, err
	}
	ds, err := store.Import(completed)
	if err != nil {
		return nil, err
	}
	stripDatasetDeviceSecrets(&ds)
	// The import path preserves these per-device toggles. Including them
	// in a shared preference row would look like an edit on every pull.
	if raw := ds.SettingsKV[prefsStoreKey]; raw != "" {
		var values map[string]json.RawMessage
		if err := json.Unmarshal([]byte(raw), &values); err != nil {
			return nil, err
		}
		for _, key := range []string{"serverMode", "connectionSegment", "backendDisabled", "aiDisabled", "aiProxyDisabled"} {
			delete(values, key)
		}
		clean, err := json.Marshal(values)
		if err != nil {
			return nil, err
		}
		ds.SettingsKV[prefsStoreKey] = string(clean)
	}
	for i := range ds.Artifacts {
		ds.Artifacts[i].BlobRef = nil
	}
	return store.Export(ds)
}

// The revision lives inside the authenticated, encrypted payload. Older
// readers ignore the additional field. It is never part of the local ledger.
func mirrorSequence(raw []byte) int64 {
	var marker struct {
		Sequence int64 `json:"cashfluxSyncSequence"`
	}
	if json.Unmarshal(raw, &marker) != nil || marker.Sequence < 1 {
		return 0
	}
	return marker.Sequence
}

// Snapshot batches upload their encrypted file contents before the log
// append. Blob storage needs a workspace ID bound to this account first.
func ensureFileWorkspace(ctx context.Context, scope conflictcheckpoint.Scope) error {
	if err := requireLiveScope(scope); err != nil {
		return err
	}
	reg := loadRegistry()
	w, ok := reg.Active()
	if !ok || scope.WorkspaceID != w.ID {
		return errors.New("file workspace changed")
	}
	pr := uistate.LoadPrefs().Normalize()
	var existing backendrpc.GetWorkspaceResponse
	if err := invokeAuthed(ctx, pr, backendrpc.MethodSyncGetWorkspace, backendrpc.GetWorkspaceRequest{ID: w.ID}, &existing); err != nil {
		return err
	}
	if err := requireLiveScope(scope); err != nil || existing.Found {
		return err
	}
	var response backendrpc.PutWorkspaceResponse
	err := invokeAuthed(ctx, pr, backendrpc.MethodSyncPutWorkspace, backendrpc.PutWorkspaceRequest{
		Workspace:       backendrpc.Workspace{ID: w.ID, Name: w.Name, Color: w.Color, Sort: workspaceSort(reg, w.ID), DeviceID: syncDeviceID()},
		ClientUpdatedAt: time.Now().UTC().Format(time.RFC3339Nano),
	}, &response)
	if err != nil {
		return err
	}
	if !response.Accepted {
		return errors.New("file workspace changed during initial sync")
	}
	return requireLiveScope(scope)
}

// An older build may have left an ordinary upload queued. Retire only this
// scope's item after a confirmed mirror. Preserve a differing earlier copy
// for recovery before removing its exact queue entry.
func retireLegacyUpload(ctx context.Context, scope conflictcheckpoint.Scope, settled []byte) error {
	queue, err := loadDurableSyncQueue()
	if err != nil {
		return err
	}
	for _, item := range queue {
		if item.WorkspaceID != scope.WorkspaceID || item.UserID != scope.AccountID || item.Force || item.Reviewed {
			continue
		}
		previous, err := portableDeviceCopy(ctx, scope, []byte(item.Dataset))
		if err != nil {
			return err
		}
		if datasetHash(previous) != datasetHash(settled) {
			if err := saveV2ConflictArchive(ctx, scope, previous, settled); err != nil {
				return err
			}
		}
		if err := requireLiveScope(scope); err != nil {
			return err
		}
		removeQueuedSyncMutationFor(item.UserID, item.WorkspaceID, item.Hash)
	}
	return nil
}

// publishDeviceMirror maintains the encrypted bootstrap/export copy. A delayed
// client cannot replace a newer mirror. An unrecognized legacy edit goes to
// review, never through an unconditional retry with a newer version.
func publishDeviceMirror(ctx context.Context, scope conflictcheckpoint.Scope, seq int64, raw []byte) error {
	syncPushMu.Lock()
	defer syncPushMu.Unlock()
	if err := requireLiveScope(scope); err != nil {
		return err
	}
	if reason := pushBlockedReason(); reason != "" {
		return errors.New(reason)
	}
	reg := loadRegistry()
	w, ok := reg.Active()
	if !ok || w.ID != scope.WorkspaceID {
		return errors.New("mirror workspace changed")
	}
	pr := uistate.LoadPrefs().Normalize()
	var existing backendrpc.GetWorkspaceResponse
	if err := invokeAuthed(ctx, pr, backendrpc.MethodSyncGetWorkspace, backendrpc.GetWorkspaceRequest{ID: w.ID}, &existing); err != nil {
		return err
	}
	if err := requireLiveScope(scope); err != nil {
		return err
	}
	meta := loadSyncMeta(w.ID)
	version := existing.Workspace.Version
	digest, err := syncengine.DatasetHash(raw)
	if err != nil {
		return err
	}
	remember := func(version int64, updated string) error {
		if err := requireLiveScope(scope); err != nil {
			return err
		}
		saveSyncMeta(w.ID, syncMeta{Server: scope.ServerID, Owner: scope.AccountID, Version: version, UpdatedAt: updated, Hash: digest})
		rememberServerWorkspaceEncrypted(w.ID)
		if err := claimDatasetForCurrentUser(); err != nil {
			return err
		}
		return retireLegacyUpload(ctx, scope, raw)
	}
	if existing.Found && existing.Workspace.ID != w.ID {
		return errors.New("unexpected mirror workspace")
	}
	if existing.Found && len(existing.Dataset) > 0 {
		if !cryptobox.IsEnvelope(existing.Dataset) {
			return errors.New("protect the legacy workspace before updating its encrypted copy")
		}
		plain, err := decryptEnvelopeSync(existing.Dataset, activePasscode)
		if err != nil {
			return syncengine.ErrWrongPasscode
		}
		previous := mirrorSequence(plain)
		if previous > seq {
			return errors.New("a newer version is available, retrying sync")
		}
		if previous == seq {
			return remember(version, existing.Workspace.UpdatedAt)
		}
		if previous == 0 && (version != meta.Version || meta.Server != scope.ServerID || meta.Owner != scope.AccountID) {
			remote, err := hydrateBackendSyncDataset(ctx, pr.ServerURL, effectiveServerToken(pr), w.ID, plain)
			if err != nil {
				return err
			}
			same, err := syncSnapshotsEquivalent(ctx, appstate.Default, scope, raw, remote)
			if err != nil {
				return err
			}
			if !same {
				item := queuedSyncMutation{UserID: scope.AccountID, WorkspaceID: w.ID, Name: w.Name, Color: w.Color, Sort: workspaceSort(reg, w.ID), DeviceID: syncDeviceID()}
				if err := reconcileLegacyClientConflict(ctx, pr, item); err != nil {
					return err
				}
				return errors.New("workspace changed during upgrade, retry sync")
			}
		}
	}
	if err := requireLiveScope(scope); err != nil {
		return err
	}
	workspace := backendrpc.Workspace{ID: w.ID, Name: w.Name, Color: w.Color, Sort: workspaceSort(reg, w.ID), DeviceID: syncDeviceID()}
	if !existing.Found {
		// Establish ownership before uploading encrypted file blobs. Only
		// use the version acknowledged for our own metadata-only create.
		var created backendrpc.PutWorkspaceResponse
		if err := invokeAuthed(ctx, pr, backendrpc.MethodSyncPutWorkspace, backendrpc.PutWorkspaceRequest{
			Workspace: workspace, ClientUpdatedAt: time.Now().UTC().Format(time.RFC3339Nano),
		}, &created); err != nil {
			return err
		}
		if !created.Accepted || created.Version < 1 {
			return errors.New("workspace changed before initial upload, retrying")
		}
		if err := requireLiveScope(scope); err != nil {
			return err
		}
		version = created.Version
	}
	prepared, err := prepareBackendSyncDatasetAt(ctx, pr.ServerURL, effectiveServerToken(pr), w.ID, raw, seq)
	if err != nil {
		return fmt.Errorf("prepare compatibility copy: %w", err)
	}
	if err := requireLiveScope(scope); err != nil {
		return err
	}
	var response backendrpc.PutWorkspaceResponse
	err = pushWorkspaceRPC(ctx, pr, backendrpc.PutWorkspaceRequest{
		Workspace:       workspace,
		ClientUpdatedAt: time.Now().UTC().Format(time.RFC3339Nano), Dataset: prepared, BaseVersion: version,
	}, &response)
	if err != nil {
		return err
	}
	if !response.Accepted {
		return errors.New("another device updated the compatibility copy, retrying")
	}
	return remember(response.Version, response.UpdatedAt)
}
