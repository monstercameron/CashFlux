// SPDX-License-Identifier: MIT

//go:build js && wasm

package app

import (
	"encoding/json"

	"github.com/monstercameron/CashFlux/internal/browserstore"
	"github.com/monstercameron/CashFlux/internal/workspace"
)

func recoveryWorkspaceName() string {
	raw, _, err := browserstore.GetSecure(workspacesKey)
	if err != nil {
		return ""
	}
	var registry workspace.Registry
	if raw != "" {
		if err := json.Unmarshal([]byte(raw), &registry); err != nil {
			return ""
		}
	}
	if registry.ActiveID != "" {
		return registry.ActiveID
	}
	return defaultWSID
}
