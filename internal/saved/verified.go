// SPDX-License-Identifier: MIT

package saved

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/monstercameron/CashFlux/internal/appstate"
	"github.com/monstercameron/CashFlux/internal/atrest"
	"github.com/monstercameron/CashFlux/internal/store"
)

// Prefix returns the journal key prefix for workspace.
func (Snapshot) Prefix(workspace string) string { return WorkspacePrefix(workspace) }

// VerifiedChain validates that s matches expectedGen and, when a journal head
// is present, verifies the full causal chain before returning ONLY the keys
// reachable from that verified head. Records outside the verified chain are
// never returned, so unchained/orphaned records remain untouched for boot
// recovery.
func (s Snapshot) VerifiedChain(expectedGen string) ([]string, map[string]string, error) {
	for _, key := range []string{GenerationKey, HeadKey, DatasetKey, OwnerKey} {
		if err := s.Errors[key]; err != nil {
			return nil, nil, err
		}
	}
	gen := s.Values[GenerationKey]
	if gen != expectedGen {
		return nil, nil, atrest.ErrRecordChanged
	}
	checkpoint := s.Values[DatasetKey]
	headRaw := s.Values[HeadKey]
	owner := s.Values[OwnerKey]
	expected := map[string]string{
		GenerationKey: gen,
		HeadKey:       headRaw,
		DatasetKey:    checkpoint,
		OwnerKey:      owner,
	}
	if headRaw == "" {
		return nil, expected, nil
	}
	if _, err := Records(checkpoint, headRaw, gen, s.Workspace, s.Read); err != nil {
		return nil, nil, err
	}
	var head Head
	if err := json.Unmarshal([]byte(headRaw), &head); err != nil {
		return nil, nil, fmt.Errorf("read dataset change head: %w", err)
	}
	if head.Generation != gen || head.BaseHash != Hash(checkpoint) || head.Workspace != s.Workspace {
		return nil, nil, errors.New("saved change head does not match the current checkpoint")
	}
	keys, err := JournalKeys(head, s.Workspace, s.Read)
	if err != nil {
		return nil, nil, err
	}
	return keys, expected, nil
}

// ClearAllPlan returns the tombstones and raw-snapshot conditions for a
// deliberate replacement or deletion of the listed workspaces (such as backup
// restore or workspace delete). Every non-empty or unreadable record under each
// listed workspace prefix is tombstoned regardless of chain state, and full
// metadata conditions (plus every tombstoned key) guard against concurrent
// writes in another window.
func (s Snapshot) ClearAllPlan(workspaces []string, expectedGen string, extraConditions ...string) (map[string]string, []string, error) {
	if s.Errors[GenerationKey] == nil && s.Values[GenerationKey] != expectedGen {
		return nil, nil, atrest.ErrRecordChanged
	}
	seen := map[string]bool{}
	var conditions []string
	addCond := func(key string) {
		if key != "" && !seen[key] {
			seen[key] = true
			conditions = append(conditions, key)
		}
	}
	for _, key := range []string{GenerationKey, HeadKey, DatasetKey, OwnerKey, WorkspacesKey} {
		addCond(key)
	}
	for _, key := range extraConditions {
		addCond(key)
	}
	var prefixes []string
	prefixSeen := map[string]bool{}
	for _, ws := range workspaces {
		if ws == "" {
			continue
		}
		p := WorkspacePrefix(ws)
		if !prefixSeen[p] {
			prefixSeen[p] = true
			prefixes = append(prefixes, p)
		}
	}
	matches := func(key string) bool {
		for _, p := range prefixes {
			if strings.HasPrefix(key, p) {
				return true
			}
		}
		return false
	}
	tombstones := map[string]string{}
	for key, val := range s.Values {
		if val != "" && matches(key) {
			tombstones[key] = ""
			addCond(key)
		}
	}
	for key := range s.Errors {
		if matches(key) {
			tombstones[key] = ""
			addCond(key)
		}
	}
	return tombstones, conditions, nil
}

// LeaveBehindPlan computes tombstones and raw-snapshot conditions when leaving
// s.Workspace on a switch, create, duplicate, or import-as-new. On a valid
// chain only verified-chain keys are tombstoned (strays remain for recovery).
// On a damaged or unreadable chain (other than a generation/workspace conflict),
// tombstones are empty and damagedErr reports the problem so the caller can log
// it and proceed without blocking the user. Full metadata conditions are always
// returned so concurrent writes in another window are refused.
func (s Snapshot) LeaveBehindPlan(expectedGen string) (map[string]string, []string, error, error) {
	conditions := []string{GenerationKey, HeadKey, DatasetKey, OwnerKey, WorkspacesKey}
	if s.Errors[GenerationKey] == nil && s.Values[GenerationKey] != expectedGen {
		return nil, conditions, nil, atrest.ErrRecordChanged
	}
	if s.Errors[WorkspacesKey] == nil {
		if actual, wErr := Workspace(s.Values[WorkspacesKey]); wErr == nil && actual != s.Workspace {
			return nil, conditions, nil, appstate.ErrStaleDataset
		}
	}
	chainKeys, _, chainErr := s.VerifiedChain(expectedGen)
	if chainErr != nil {
		if errors.Is(chainErr, atrest.ErrRecordChanged) {
			return nil, conditions, nil, chainErr
		}
		return nil, conditions, chainErr, nil
	}
	tombstones := make(map[string]string, len(chainKeys))
	for _, key := range chainKeys {
		tombstones[key] = ""
	}
	return tombstones, conditions, nil, nil
}

// CheckInactiveDelete verifies that a concurrent tab has not switched into
// deletedWS or changed the open generation before removing an inactive
// workspace atomically.
func (s Snapshot) CheckInactiveDelete(prevActive, deletedWS, expectedGen string) error {
	if s.Errors[GenerationKey] == nil && s.Values[GenerationKey] != expectedGen {
		return atrest.ErrRecordChanged
	}
	if s.Errors[WorkspacesKey] == nil {
		if actual, err := Workspace(s.Values[WorkspacesKey]); err == nil && (actual != prevActive || actual == deletedWS) {
			return appstate.ErrStaleDataset
		}
	}
	return nil
}

// WithPrefs returns portable dataset JSON with cashflux:prefs set to rawPrefs.
func (Snapshot) WithPrefs(portable, rawPrefs string) ([]byte, error) {
	ds, err := store.Import([]byte(portable))
	if err != nil {
		return nil, fmt.Errorf("decode rebased dataset: %w", err)
	}
	if ds.SettingsKV == nil {
		ds.SettingsKV = map[string]string{}
	}
	ds.SettingsKV["cashflux:prefs"] = rawPrefs
	out, err := store.Export(ds)
	if err != nil {
		return nil, fmt.Errorf("encode rebased dataset: %w", err)
	}
	return out, nil
}
