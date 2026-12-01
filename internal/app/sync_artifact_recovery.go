// SPDX-License-Identifier: MIT

//go:build js && wasm

package app

import (
	"context"
	"errors"
	"strings"

	"github.com/monstercameron/CashFlux/internal/appstate"
	"github.com/monstercameron/CashFlux/internal/conflictcheckpoint"
	"github.com/monstercameron/CashFlux/internal/domain"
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
