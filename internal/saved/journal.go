// SPDX-License-Identifier: MIT

package saved

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/monstercameron/CashFlux/internal/store"
)

// A head authenticates the exact checkpoint and workspace to which its immutable
// chain belongs. Each transition is a separate ENC3 record. A head and generation
// advance in the SAME strict transaction as those records; the CAS rejects stale
// tabs. An interrupted or failed commit cannot publish a partially written chain.
type Head struct {
	Version    int    `json:"version"`
	Workspace  string `json:"workspace"`
	BaseHash   string `json:"baseHash"`
	Generation string `json:"generation"`
	Tail       string `json:"tail"`
	Cursor     uint64 `json:"cursor,omitempty"`
}

// Node is one save in the journal: the keys of its records, and the save before it. Its generations and
// cursors chain, so that a missing or foreign node shows.
type Node struct {
	Parent           string   `json:"parent,omitempty"`
	Keys             []string `json:"keys"`
	Generation       string   `json:"generation,omitempty"`
	ParentGeneration string   `json:"parentGeneration,omitempty"`
	BaseHash         string   `json:"baseHash,omitempty"`
	Workspace        string   `json:"workspace,omitempty"`
	From             uint64   `json:"from,omitempty"`
	Through          uint64   `json:"through,omitempty"`
}

// WorkspacePrefix is what the keys of a workspace's journal begin with.
func WorkspacePrefix(workspace string) string {
	return RecordPrefix + Hash(workspace) + ":"
}

// intact is read for records whose checksum is right.
func intact(read func(string) (string, bool, error)) func(string) (string, bool, error) {
	return func(key string) (string, bool, error) {
		value, exists, err := read(key)
		if err == nil {
			err = checkSum(value)
		}
		return value, exists, err
	}
}

// Records validates the complete chain before callers apply ANY row.
// Missing/unreadable records fail closed rather than presenting an older ledger.
func Records(raw, headRaw, generation, workspace string, read func(string) (string, bool, error)) ([]store.RecordChange, error) {
	if headRaw == "" {
		return nil, nil
	}
	var head Head
	if err := json.Unmarshal([]byte(headRaw), &head); err != nil {
		return nil, fmt.Errorf("read dataset change head: %w", err)
	}
	baseHash := Hash(raw)
	if head.Generation != generation {
		// A distinct complete checkpoint supersedes an older chain. A generation
		// bump alone cannot discard journaled writes beneath the SAME checkpoint.
		if head.BaseHash != baseHash {
			return nil, nil
		}
		return nil, errors.New("the saved checkpoint and change journal have inconsistent generations")
	}
	if head.Version != 1 || head.Workspace != workspace {
		return nil, errors.New("saved changes belong to a different workspace or format")
	}
	if head.BaseHash != baseHash {
		return nil, errors.New("saved changes do not match the dataset checkpoint")
	}

	var nodes []Node
	seen, read := map[string]bool{}, intact(read)
	nodeGeneration, nodeCursor := head.Generation, head.Cursor
	for key := head.Tail; key != ""; {
		if seen[key] || !strings.HasPrefix(key, WorkspacePrefix(workspace)) {
			return nil, errors.New("saved change chain is invalid")
		}
		seen[key] = true
		value, exists, err := read(key)
		if err != nil {
			return nil, err
		}
		if !exists {
			return nil, fmt.Errorf("saved change batch is missing: %s", key)
		}
		var node Node
		if err := json.Unmarshal([]byte(value), &node); err != nil {
			return nil, fmt.Errorf("read saved change batch: %w", err)
		}
		if node.Generation != "" {
			if node.Generation != nodeGeneration || node.Workspace != workspace || node.BaseHash != baseHash || node.Through != nodeCursor || node.Through != node.From+1 {
				return nil, errors.New("saved change generations or cursors do not chain")
			}
			nodeGeneration, nodeCursor = node.ParentGeneration, node.From
		}
		nodes = append(nodes, node)
		key = node.Parent
	}
	if generation := Generation(raw); generation != "" && (nodeGeneration != generation || nodeCursor != 0) {
		return nil, errors.New("saved changes do not chain from the checkpoint generation")
	}
	var records []store.RecordChange
	for i := len(nodes) - 1; i >= 0; i-- {
		for _, key := range nodes[i].Keys {
			if !strings.HasPrefix(key, WorkspacePrefix(workspace)) || seen[key] {
				return nil, errors.New("saved record key is invalid or repeated")
			}
			seen[key] = true
			value, exists, err := read(key)
			if err != nil {
				return nil, err
			}
			if !exists {
				return nil, fmt.Errorf("saved record is missing: %s", key)
			}
			var record store.RecordChange
			if err := json.Unmarshal([]byte(value), &record); err != nil {
				return nil, fmt.Errorf("read saved record: %w", err)
			}
			records = append(records, record)
		}
	}
	return records, nil
}

// JournalKeys returns every key that the journal under head occupies.
func JournalKeys(head Head, workspace string, read func(string) (string, bool, error)) ([]string, error) {
	var keys []string
	seen, read := map[string]bool{}, intact(read)
	prefix := WorkspacePrefix(workspace)
	for key := head.Tail; key != ""; {
		if seen[key] || !strings.HasPrefix(key, prefix) {
			return nil, errors.New("saved change chain is invalid")
		}
		seen[key] = true
		raw, exists, err := read(key)
		if err != nil {
			return nil, err
		}
		if !exists {
			return nil, fmt.Errorf("saved change batch is missing: %s", key)
		}
		var node Node
		if err := json.Unmarshal([]byte(raw), &node); err != nil {
			return nil, fmt.Errorf("read saved change batch: %w", err)
		}
		for _, recordKey := range node.Keys {
			if !strings.HasPrefix(recordKey, prefix) || seen[recordKey] {
				return nil, errors.New("saved journal record key is invalid or repeated")
			}
			seen[recordKey] = true
			keys = append(keys, recordKey)
		}
		keys = append(keys, key)
		key = node.Parent
	}
	return keys, nil
}

// Portable returns the exported household of a checkpoint with the records of its journal applied. The
// checkpoint may also be a plain export.
func Portable(checkpoint string, records []store.RecordChange) (string, error) {
	dataset, _, err := Dataset([]byte(checkpoint))
	if err != nil {
		return "", err
	}
	if len(records) == 0 {
		return string(dataset), nil
	}
	ds, err := store.Import(dataset)
	if err != nil {
		return "", err
	}
	st, err := store.NewMemory()
	if err != nil {
		return "", err
	}
	defer st.Close()
	if err := st.Load(ds); err != nil {
		return "", err
	}
	if err := st.ReplayFrom(records, store.JournalUnits(dataset, ds.Settings.TwoDecimals)); err != nil {
		return "", err
	}
	ds, err = st.Snapshot()
	if err != nil {
		return "", err
	}
	data, err := store.Export(ds)
	return string(data), err
}
