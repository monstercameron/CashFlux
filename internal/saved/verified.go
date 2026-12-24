// SPDX-License-Identifier: MIT

package saved

import (
	"encoding/json"
	"errors"
	"fmt"

	"github.com/monstercameron/CashFlux/internal/atrest"
	"github.com/monstercameron/CashFlux/internal/store"
)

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
