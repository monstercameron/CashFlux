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
	"github.com/monstercameron/CashFlux/internal/prefs"
	"github.com/monstercameron/CashFlux/internal/syncengine"
	"github.com/monstercameron/CashFlux/internal/syncstate"
)

var errCompetingSyncClients = errors.New("Another device keeps changing the server copy. Review the preserved copies and choose which device should win.")

func competingLegacyAuthority(meta syncMeta, hash string, now time.Time) bool {
	if hash == "" || meta.AuthorityHash != hash {
		return false
	}
	if meta.AuthorityReview {
		return true
	}
	age := now.Sub(meta.AuthorityAt)
	return !meta.AuthorityAt.IsZero() && age >= 0 && age < 2*time.Minute
}

// reconcileLegacyClientConflict runs under syncPushMu. It never applies the
// remote dataset to this device and never sends Force: the final write uses the
// exact server version whose copy was preserved.
func reconcileLegacyClientConflict(ctx context.Context, pr prefs.Prefs, item queuedSyncMutation) error {
	scope, ok := currentV2Scope()
	app := appstate.Default
	if !ok || app == nil || scope.WorkspaceID != item.WorkspaceID || !syncstate.PushableEntry(scopedEntry(item), scope.AccountID) || tabSuperseded() {
		return errors.New("the queued change no longer matches the active workspace")
	}
	owner := datasetOwner()
	if owner.ServerID != scope.ServerID || owner.UserID != scope.AccountID {
		return errors.New("client ownership must be verified before resolving this conflict")
	}
	var remote backendrpc.GetWorkspaceResponse
	if hostedPullWorkspaceRPC != nil {
		if err := hostedPullWorkspaceRPC(ctx, pr, backendrpc.GetWorkspaceRequest{ID: item.WorkspaceID}, &remote); err != nil {
			return fmt.Errorf("read server copy: %w", err)
		}
	} else if err := invokeAuthed(ctx, pr, backendrpc.MethodSyncGetWorkspace, backendrpc.GetWorkspaceRequest{ID: item.WorkspaceID}, &remote); err != nil {
		return fmt.Errorf("read server copy: %w", err)
	}
	if !remote.Found || remote.Workspace.ID != item.WorkspaceID || remote.Workspace.Version < 1 || len(remote.Dataset) == 0 {
		return errors.New("the current server copy or version is unavailable")
	}
	if !cryptobox.IsEnvelope(remote.Dataset) {
		return errors.New("the current server copy is not protected")
	}
	serverJSON, err := hydrateBackendSyncDataset(ctx, pr.ServerURL, effectiveServerToken(pr), item.WorkspaceID, remote.Dataset)
	if errors.Is(err, syncengine.ErrNewerApp) {
		setSyncNewerAppStatus()
		return syncengine.ErrNewerApp
	}
	if err != nil {
		return fmt.Errorf("open server copy: %w", err)
	}
	if current, valid := currentV2Scope(); !valid || !current.Same(scope) || appstate.Default != app || tabSuperseded() {
		return errors.New("workspace changed while reading the server copy")
	}
	localRevision := app.Rev()
	localJSON, err := app.ExportJSONRedacted()
	if err != nil {
		return fmt.Errorf("read current client copy: %w", err)
	}
	localHash := datasetHash(localJSON)
	meta := loadSyncMeta(item.WorkspaceID)
	matches, err := syncSnapshotsEquivalent(ctx, app, scope, localJSON, serverJSON)
	if err != nil {
		return fmt.Errorf("compare client and server copies: %w", err)
	}
	if current, valid := currentV2Scope(); !valid || !current.Same(scope) || appstate.Default != app || app.Rev() != localRevision || tabSuperseded() {
		return errors.New("client data changed while comparing copies; retry with the latest data")
	}
	if matches && (item.Hash == "" || item.Hash == localHash) {
		if item.Hash != "" {
			removeQueuedSyncMutationFor(item.UserID, item.WorkspaceID, item.Hash)
		}
		meta.UpdatedAt, meta.Version, meta.Hash = remote.Workspace.UpdatedAt, remote.Workspace.Version, localHash
		meta.Owner, meta.Server, meta.AuthorityReview = scope.AccountID, scope.ServerID, false
		saveSyncMeta(item.WorkspaceID, meta)
		noteSyncActivity()
		pending := pendingSyncCount()
		state := "synced"
		if pending > 0 {
			state = "syncing"
		}
		setSyncStatus(syncStatus{State: state, Pending: pending, LastSyncedAt: time.Now().UTC().Format(time.RFC3339Nano)})
		if pending > 0 {
			flushBackendSyncQueue()
		}
		return nil
	}
	if meta.AuthorityReview && competingLegacyAuthority(meta, localHash, time.Now()) {
		return errCompetingSyncClients
	}
	if err := syncengine.CheckDestructiveGuard(serverJSON, localJSON, false); err != nil {
		return err
	}
	conflict := syncengine.StoredConflict{Checkpoint: conflictcheckpoint.Checkpoint{Scope: scope}, ServerJSON: serverJSON}
	if err := preserveV2Conflict(ctx, conflict, localJSON); err != nil {
		return err
	}
	if current, valid := currentV2Scope(); !valid || !current.Same(scope) || appstate.Default != app || app.Rev() != localRevision || tabSuperseded() {
		return errors.New("client data changed while protecting the conflict; retrying will use the latest copy")
	}
	if competingLegacyAuthority(meta, localHash, time.Now()) {
		// Retain a durable action target as well as the protected archives so
		// the existing conflict UI can honor an explicit Keep my copy choice.
		item.Dataset, item.Hash, item.ClientUpdatedAt, item.BaseVersion = string(localJSON), localHash, time.Now().UTC().Format(time.RFC3339Nano), remote.Workspace.Version
		backup, err := json.Marshal(item)
		if err != nil {
			return err
		}
		if err := awaitV2Write(syncConflictPrefix+item.WorkspaceID, string(backup)); err != nil {
			return fmt.Errorf("save client conflict choice: %w", err)
		}
		meta.AuthorityReview = true
		encoded, err := json.Marshal(meta)
		if err != nil {
			return err
		}
		if err := awaitV2Write(syncMetaKey(item.WorkspaceID), string(encoded)); err != nil {
			return fmt.Errorf("save competing-device state: %w", err)
		}
		return errCompetingSyncClients
	}
	complete, err := app.CompleteArtifactSnapshotWithResolver(localJSON, syncArtifactResolver(ctx, app, scope))
	if err != nil {
		return fmt.Errorf("prepare client files: %w", err)
	}
	prepared, err := prepareBackendSyncDataset(ctx, pr.ServerURL, effectiveServerToken(pr), item.WorkspaceID, complete)
	if err != nil {
		return fmt.Errorf("prepare client copy: %w", err)
	}
	if current, valid := currentV2Scope(); !valid || !current.Same(scope) || appstate.Default != app || app.Rev() != localRevision || tabSuperseded() {
		return errors.New("client data changed before sync; retrying will use the latest copy")
	}
	var response backendrpc.PutWorkspaceResponse
	err = pushWorkspaceRPC(ctx, pr, backendrpc.PutWorkspaceRequest{
		Workspace: backendrpc.Workspace{ID: item.WorkspaceID, Name: item.Name, Color: item.Color, Sort: item.Sort, DeviceID: item.DeviceID},
		Dataset:   prepared, ClientUpdatedAt: time.Now().UTC().Format(time.RFC3339Nano), BaseVersion: remote.Workspace.Version,
	}, &response)
	if err != nil {
		return fmt.Errorf("publish client copy: %w", err)
	}
	if !response.Accepted {
		return errors.New("server changed while preserving the conflict; the client copy remains queued")
	}
	if current, valid := currentV2Scope(); !valid || !current.Same(scope) || appstate.Default != app || tabSuperseded() {
		return errors.New("workspace changed after sync; the queued change was retained")
	}
	removeQueuedSyncMutationFor(item.UserID, item.WorkspaceID, item.Hash)
	rebaseQueuedSuccessorAfterAck(item, response.Version)
	saveSyncMeta(item.WorkspaceID, syncMeta{UpdatedAt: response.UpdatedAt, Version: response.Version, Hash: localHash, Owner: scope.AccountID, Server: scope.ServerID, AuthorityHash: localHash, AuthorityAt: time.Now().UTC()})
	if err := claimDatasetForCurrentUser(); err != nil {
		return fmt.Errorf("save dataset owner: %w", err)
	}
	noteSyncActivity()
	pending := pendingSyncCount()
	state := "synced"
	if pending > 0 {
		state = "syncing"
	}
	setSyncStatus(syncStatus{State: state, Pending: pending, LastSyncedAt: time.Now().UTC().Format(time.RFC3339Nano)})
	if pending > 0 {
		flushBackendSyncQueue()
	}
	return nil
}
