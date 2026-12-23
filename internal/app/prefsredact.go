// SPDX-License-Identifier: MIT

// Pure helpers for keeping this device's server credentials out of anything
// that leaves it. No build tag and no syscall/js, so they unit-test natively —
// the project rule is that logic lives in platform-independent code and the
// wasm layer is a thin shell over it (see CLAUDE.md "Clean architecture").
package app

import (
	"encoding/json"
	"strings"

	"github.com/monstercameron/CashFlux/internal/appstate"
	"github.com/monstercameron/CashFlux/internal/theme"
	"github.com/monstercameron/CashFlux/internal/store"
)

// connectionPrefKeys are the fields of cashflux:prefs that describe THIS
// device's connection to a server rather than anything about the workspace:
// the endpoint, the bearer token, and the CSRF token.
//
// They exist as a named list because prefs travels — it is one of
// perWorkspaceKeys, so it is bundled into every workspace blob and into every
// exported workspace file. That meant an export written to the user's Downloads
// carried a live access token in plain text (wsExport's own comment claimed the
// file "carries no secrets"), and importing somebody else's file silently
// repointed the app at their server under their credential. Neither belongs in
// a file whose whole purpose is to be moved between machines and shared.
var connectionPrefKeys = []string{"serverUrl", "serverToken", "serverCsrf"}

// stripConnectionPrefs returns bundle with the connection fields removed from
// its prefs entry, leaving every other preference intact.
//
// It edits the JSON generically rather than round-tripping through prefs.Prefs
// so a preference this package does not know about cannot be silently dropped
// on the way through — losing a user's settings to a security fix would be its
// own bug. A bundle with no prefs, or prefs that will not parse, is returned
// unchanged except that unparseable prefs are dropped entirely: something we
// cannot read is something we cannot promise is clean.
func stripConnectionPrefs(bundle map[string]string) map[string]string {
	out := make(map[string]string, len(bundle))
	for k, v := range bundle {
		out[k] = v
	}
	raw, ok := out[prefsStoreKey]
	if !ok || strings.TrimSpace(raw) == "" {
		return out
	}
	var fields map[string]any
	if err := json.Unmarshal([]byte(raw), &fields); err != nil {
		delete(out, prefsStoreKey)
		return out
	}
	for _, key := range connectionPrefKeys {
		delete(fields, key)
	}
	cleaned, err := json.Marshal(fields)
	if err != nil {
		delete(out, prefsStoreKey)
		return out
	}
	out[prefsStoreKey] = string(cleaned)
	return out
}

// workspaceFromFile returns the values of a workspace from a file as this device may keep them.
//
// An imported file is untrusted input: it may be a colleague's export, or a
// file handed over by somebody who wants this browser talking to their
// server. Stripping the connection fields on the way IN — not just on the way
// out — means an older export written before the export-side strip existed,
// or one hand-edited to add them back, still cannot inject an endpoint or a
// bearer token into this device's prefs. For the same reason the household in
// it gets the AI address of this device in place of its own.
func workspaceFromFile(bundle map[string]string, aiAddress string) (map[string]string, error) {
	out := stripConnectionPrefs(bundle)
	theme.CheckSaved(out)
	saved := out[datasetStoreKey]
	if strings.TrimSpace(saved) == "" {
		return out, nil
	}
	clean, err := appstate.DatasetWithAIAddress([]byte(saved), aiAddress)
	if err != nil {
		return nil, err
	}
	out[datasetStoreKey] = string(clean)
	return out, nil
}

// datasetsFromFile returns the households of a backup with the AI address of this device.
func datasetsFromFile(saved []string, aiAddress string) ([]string, error) {
	out := make([]string, 0, len(saved))
	for _, one := range saved {
		clean, err := appstate.DatasetWithAIAddress([]byte(one), aiAddress)
		if err != nil {
			return nil, err
		}
		out = append(out, string(clean))
	}
	return out, nil
}

// prefsStoreKey is the canonical localStorage key holding this device's prefs.
const prefsStoreKey = "cashflux:prefs"

// stripConnectionPrefsJSON removes the connection fields from a raw prefs JSON
// value, for the callers that hold the prefs string on its own rather than
// inside a workspace bundle (the full backup envelope).
//
// Empty in, empty out. Unparseable in, EMPTY out: a prefs value we cannot read
// is one we cannot promise is clean, and losing appearance settings is a far
// smaller harm than writing an unexamined credential into a file.
func stripConnectionPrefsJSON(raw string) string {
	if strings.TrimSpace(raw) == "" {
		return ""
	}
	return stripConnectionPrefs(map[string]string{prefsStoreKey: raw})[prefsStoreKey]
}

// stripDatasetConnectionPrefs removes this device's server credentials from a
// dataset immediately before it is encrypted for upload. The local protected
// checkpoint keeps its own connection; another browser must use its own.
func stripDatasetConnectionPrefs(settings map[string]string) bool {
	raw, ok := settings[prefsStoreKey]
	if !ok {
		return false
	}
	clean := stripConnectionPrefsJSON(raw)
	if clean == raw {
		return false
	}
	if clean == "" {
		delete(settings, prefsStoreKey)
	} else {
		settings[prefsStoreKey] = clean
	}
	return true
}

// stripDatasetDeviceSecrets is the final outgoing-snapshot boundary. Queue
// replay and explicit server-copy replacement both pass through it, including
// older datasets that may still carry a device-scoped OpenAI key.
func stripDatasetDeviceSecrets(ds *store.Dataset) bool {
	changed := stripDatasetConnectionPrefs(ds.SettingsKV)
	if ds.Settings.OpenAIKey != "" {
		ds.Settings.OpenAIKey = ""
		changed = true
	}
	return changed
}

// datasetStoreKey is the localStorage key holding the autosaved dataset, so the
// app's data survives a page reload (previously every reload reset to the sample
// dataset). The OpenAI key is redacted before saving — it stays session-only.
const datasetStoreKey = "cashflux:dataset"
