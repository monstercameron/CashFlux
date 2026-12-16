// SPDX-License-Identifier: MIT

package app

import (
	"encoding/json"
	"slices"
	"sync"

	"github.com/monstercameron/CashFlux/internal/workspace"
)

// registryMemo remembers the last decoded workspace registry, keyed by the exact
// stored JSON. Hot guards (the notification job checks the active workspace on
// every slice) read the registry far more often than anything writes it, so
// decoding the same string again is wasted work. Keying on the raw value means
// every writer — saveRegistry, workspace switches, backup restore, recovery —
// invalidates the memo simply by storing a different string; nothing has to
// remember to clear it.
type registryMemo struct {
	mu    sync.Mutex
	raw   string
	value workspace.Registry
	ok    bool
}

// decoded returns the registry stored as raw, decoding only when raw differs from
// the last call. Malformed JSON yields whatever json.Unmarshal managed to fill in,
// exactly as an uncached decode with the error ignored would. The result shares
// its Workspaces slice with the memo, so callers must treat it as read-only; use
// load for a copy that is safe to modify.
func (m *registryMemo) decoded(raw string) workspace.Registry {
	if raw == "" {
		return workspace.Registry{}
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if !m.ok || m.raw != raw {
		var r workspace.Registry
		_ = json.Unmarshal([]byte(raw), &r)
		m.raw, m.value, m.ok = raw, r, true
	}
	return m.value
}

// load returns the registry stored as raw with its own copy of the workspace
// list, so a caller that edits it in place can never change the memo.
func (m *registryMemo) load(raw string) workspace.Registry {
	r := m.decoded(raw)
	r.Workspaces = slices.Clone(r.Workspaces)
	return r
}

// workspaceRegistryMemo backs loadRegistry and recordWorkspace.
var workspaceRegistryMemo registryMemo
