// SPDX-License-Identifier: MIT

//go:build js && wasm

package app

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/monstercameron/CashFlux/internal/appstate"
	"github.com/monstercameron/CashFlux/internal/artifacts"
	"github.com/monstercameron/CashFlux/internal/conflictcheckpoint"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/store"
	"github.com/monstercameron/CashFlux/internal/uistate"
)

// syncArtifactResolver only returns a blob addressed by the artifact's stored
// server hash; downloadBackendArtifactBlob verifies that hash before decrypting.
func syncArtifactResolver(ctx context.Context, app *appstate.App, scope conflictcheckpoint.Scope) func(domain.Artifact) ([]byte, error) {
	pr := uistate.LoadPrefs().Normalize()
	endpoint := normalizedBackendEndpoint(pr.ServerURL)
	validScope := func() bool {
		current, valid := currentV2Scope()
		return valid && current.Same(scope) && appstate.Default == app && !tabSuperseded() && normalizedBackendEndpoint(uistate.LoadPrefs().Normalize().ServerURL) == endpoint
	}
	return func(art domain.Artifact) ([]byte, error) {
		if art.BlobRef == nil || strings.TrimSpace(art.BlobRef.Hash) == "" {
			return nil, errors.New("no server copy is recorded for this file")
		}
		if !validScope() {
			return nil, errors.New("workspace changed while recovering the file")
		}
		data, err := downloadBackendArtifactBlob(ctx, endpoint, effectiveServerToken(pr), scope.WorkspaceID, art.BlobRef.Hash)
		if !validScope() {
			return nil, errors.New("workspace changed while recovering the file")
		}
		return data, err
	}
}

// syncSnapshotsEquivalent compares actual file bytes while ignoring only the
// storage-specific blob reference and device-only secrets. A missing file is
// an error, not evidence that the two copies are equivalent.
func syncSnapshotsEquivalent(ctx context.Context, app *appstate.App, scope conflictcheckpoint.Scope, local, remote []byte) (bool, error) {
	if err := ctx.Err(); err != nil {
		return false, err
	}
	current, ok := currentV2Scope()
	if !ok || !current.Same(scope) || appstate.Default != app || tabSuperseded() {
		return false, errors.New("workspace changed before comparing copies")
	}
	complete, err := app.CompleteArtifactSnapshotWithResolver(local, syncArtifactResolver(ctx, app, scope))
	if err != nil {
		return false, fmt.Errorf("complete client files: %w", err)
	}
	matches, err := compareCompletedSyncSnapshots(complete, remote)
	if err != nil {
		return false, err
	}
	if err := ctx.Err(); err != nil {
		return false, err
	}
	current, ok = currentV2Scope()
	if !ok || !current.Same(scope) || appstate.Default != app || tabSuperseded() {
		return false, errors.New("workspace changed while comparing copies")
	}
	return matches, nil
}

func compareCompletedSyncSnapshots(complete, remote []byte) (bool, error) {
	client, err := store.Import(complete)
	if err != nil {
		return false, err
	}
	server, err := store.Import(remote)
	if err != nil {
		return false, err
	}
	for label, dataset := range map[string][]domain.Artifact{"client": client.Artifacts, "server": server.Artifacts} {
		for i := range dataset {
			a := &dataset[i]
			if artifacts.IsBinaryKind(a.Kind) && (a.Size > 0 || a.BlobRef != nil) && (len(a.Bytes) == 0 || (a.Size > 0 && len(a.Bytes) != a.Size)) {
				return false, fmt.Errorf("%s copy is missing file %s", label, a.ID)
			}
		}
	}
	stripDatasetDeviceSecrets(&client)
	stripDatasetDeviceSecrets(&server)
	for i := range client.Artifacts {
		client.Artifacts[i].BlobRef = nil
	}
	for i := range server.Artifacts {
		server.Artifacts[i].BlobRef = nil
	}
	clientJSON, err := store.Export(client)
	if err != nil {
		return false, err
	}
	serverJSON, err := store.Export(server)
	if err != nil {
		return false, err
	}
	return bytes.Equal(clientJSON, serverJSON), nil
}
