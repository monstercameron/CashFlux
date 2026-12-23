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

// Snapshot is everything that is kept of a household, read in one transaction.
type Snapshot struct {
	// Values are those that could be read. A deleted one may be there as "".
	Values map[string]string
	// Errors say why the others could not be read.
	Errors map[string]error
	// Workspace is the one that was open when it was read.
	Workspace string
	// Open undoes the passcode encryption of early versions. It returns anything else as it is. Without
	// it a household that needs it cannot be read.
	Open func(raw string) (string, error)
	// Stored returns a value as it lies on the device, for the copy of what could not be read.
	Stored func(key string) (string, bool)
}

// Read returns a value, whether it is there, and why it cannot be read.
func (s Snapshot) Read(key string) (string, bool, error) {
	value, present := s.Values[key]
	if err := s.Errors[key]; err != nil {
		return "", true, err
	}
	return value, present, nil
}

func (s Snapshot) checkpoint(raw string) ([]byte, *appstate.ParsedDataset, error) {
	if s.Open != nil {
		opened, err := s.Open(raw)
		if err != nil {
			return nil, nil, err
		}
		raw = opened
	}
	data, _, err := Dataset([]byte(raw))
	if err != nil {
		return nil, nil, err
	}
	parsed, err := appstate.ParseDataset(data)
	if err != nil {
		return nil, nil, fmt.Errorf("validate saved checkpoint: %w", err)
	}
	return data, parsed, nil
}

// Recover returns the exported household, a parsed form of it, and whether the device should be repaired
// with it. It prefers the live checkpoint (the most recently published one), then its backup of the same
// workspace. It never orders random generations or wall clocks. Legacy journals are anchored by the
// head's base hash; new nodes additionally chain generations and logical cursors. Unusable branches
// remain in the recovery copy.
//
// What a newer version wrote is not repaired, and an older backup never takes its place: then the error
// is both ErrNoCheckpoint and store.ErrNewer.
//
// The parsed form is only there for an unchanged checkpoint. Any replay clears it, so that nobody
// loads the journal's base by accident.
func (s Snapshot) Recover() (string, *appstate.ParsedDataset, bool, error) {
	checkpoint := s.Values[DatasetKey]
	data, parsed, err := s.checkpoint(checkpoint)
	repair := s.Errors[DatasetKey] != nil || s.Errors[GenerationKey] != nil
	for _, unread := range s.Errors {
		if errors.Is(unread, atrest.ErrNewer) {
			err = fmt.Errorf("%w: %w", store.ErrNewer, unread)
		}
	}
	if errors.Is(err, store.ErrNewer) {
		return "", nil, false, fmt.Errorf("%w: %w", ErrNoCheckpoint, err)
	}
	if err != nil || s.Errors[DatasetKey] != nil {
		var backup Backup
		if s.Errors[BackupKey] != nil || json.Unmarshal([]byte(s.Values[BackupKey]), &backup) != nil || backup.Workspace != s.Workspace || backup.Owner != s.Values[OwnerKey] {
			return "", nil, false, fmt.Errorf("%w: %v", ErrNoCheckpoint, errors.Join(err, s.Errors[DatasetKey]))
		}
		checkpoint = backup.Checkpoint
		data, parsed, err = s.checkpoint(checkpoint)
		if err != nil {
			return "", nil, false, fmt.Errorf("%w: %w", ErrNoCheckpoint, err)
		}
		repair = true
	}
	var head Head
	baseDataset := string(data)
	headRaw := s.Values[HeadKey]
	if newerHead(headRaw) {
		return "", nil, false, fmt.Errorf("%w: read the journal: %w", ErrNoCheckpoint, store.ErrNewer)
	}
	if s.Errors[HeadKey] != nil || (headRaw != "" && json.Unmarshal([]byte(headRaw), &head) != nil) {
		headRaw, head = "", Head{}
		repair = true
	}
	if headRaw == "" || head.Version != 1 || head.Workspace != s.Workspace || head.BaseHash != Hash(checkpoint) {
		if recovered, ok := s.findHead(checkpoint); ok {
			head = recovered
			raw, _ := json.Marshal(head)
			headRaw = string(raw)
			repair = true
		}
	}
	if headRaw == "" {
		if generation := Generation(checkpoint); generation != "" && generation != s.Values[GenerationKey] {
			repair = true
		}
		return string(data), parsed, repair || s.HasUnclaimed(nil), nil
	}
	if head.Version == 1 && head.Workspace != s.Workspace && head.BaseHash == Hash(checkpoint) {
		// A matching authenticated head binds this checkpoint to the other
		// workspace. Without an independently anchored local chain, do not
		// relabel its household as the newly active workspace.
		return "", nil, false, fmt.Errorf("the saved checkpoint belongs to another workspace: %w", appstate.ErrStaleDataset)
	}
	if head.Generation != s.Values[GenerationKey] {
		repair = true
	}
	if head.Version != 1 || head.Workspace != s.Workspace || head.BaseHash != Hash(checkpoint) {
		return string(data), parsed, true, nil
	}
	if records, err := Records(checkpoint, headRaw, head.Generation, s.Workspace, s.Read); err == nil {
		portable, err := Portable(baseDataset, records)
		if err == nil {
			keys, keyErr := JournalKeys(head, s.Workspace, s.Read)
			claimed := map[string]bool{}
			for _, key := range keys {
				claimed[key] = true
			}
			return portable, nil, repair || keyErr != nil || s.HasUnclaimed(claimed), nil
		}
	}
	repair = true
	// Walk backwards first, then validate/replay oldest to newest. If the tail
	// is damaged, independently authenticated earlier nodes can still be used.
	nodes, seen, complete := s.nodes(head)
	if !complete {
		if recovered, ok := s.findHead(checkpoint); ok && recovered.Tail != head.Tail {
			head = recovered
			nodes, seen, _ = s.nodes(head)
		}
	}
	var changes []store.RecordChange
	claimed := map[string]bool{}
	priorGeneration := Generation(checkpoint)
	var cursor uint64
	for i := len(nodes) - 1; i >= 0; i-- {
		node := nodes[i]
		if node.Generation != "" {
			if node.Workspace != s.Workspace || node.BaseHash != Hash(checkpoint) || node.From != cursor || node.Through != node.From+1 || (priorGeneration != "" && node.ParentGeneration != priorGeneration) {
				repair = true
				break
			}
		}
		var batch []store.RecordChange
		valid := true
		for _, key := range node.Keys {
			if claimed[key] || seen[key] || !strings.HasPrefix(key, WorkspacePrefix(s.Workspace)) {
				valid = false
				break
			}
			raw, present, err := s.Read(key)
			var record store.RecordChange
			if err != nil || !present || json.Unmarshal([]byte(raw), &record) != nil {
				valid = false
				break
			}
			claimed[key] = true
			batch = append(batch, record)
		}
		if !valid {
			repair = true
			break
		}
		// SQLite validates the complete batch atomically, including tables and
		// row constraints. Keep the preceding valid prefix on a bad later batch.
		candidate := append(append([]store.RecordChange(nil), changes...), batch...)
		portable, err := Portable(baseDataset, candidate)
		if err != nil {
			repair = true
			break
		}
		data, changes, parsed = []byte(portable), candidate, nil
		priorGeneration, cursor = node.Generation, node.Through
	}
	if priorGeneration != "" && (priorGeneration != head.Generation || cursor != head.Cursor) {
		repair = true
	}
	for key := range seen {
		claimed[key] = true
	}
	return string(data), parsed, repair || s.HasUnclaimed(claimed), nil
}

// newerHead reports whether a newer version wrote the head of the journal. That one may have changed the
// form of a field, so the version is read by itself: otherwise the head would pass for a damaged one.
func newerHead(raw string) bool {
	var head struct {
		Version int `json:"version"`
	}
	return json.Unmarshal([]byte(raw), &head) == nil && head.Version > 1
}

func (s Snapshot) nodes(head Head) ([]Node, map[string]bool, bool) {
	var nodes []Node
	seen := map[string]bool{}
	for key := head.Tail; key != ""; {
		if seen[key] || !strings.HasPrefix(key, WorkspacePrefix(s.Workspace)) {
			return nil, seen, false
		}
		seen[key] = true
		raw, have, err := s.Read(key)
		var node Node
		if err != nil || !have || raw == "" || json.Unmarshal([]byte(raw), &node) != nil {
			return nil, seen, false
		}
		nodes = append(nodes, node)
		key = node.Parent
	}
	return nodes, seen, true
}

// New nodes carry their own authenticated checkpoint and causal links. With no
// usable head, replay only the unique prefix; a fork stops at its common parent.
func (s Snapshot) findHead(checkpoint string) (Head, bool) {
	base := Hash(checkpoint)
	head := Head{Version: 1, Workspace: s.Workspace, BaseHash: base, Generation: Generation(checkpoint)}
	for {
		var next string
		var chosen Node
		for key, raw := range s.Values {
			if !strings.HasPrefix(key, WorkspacePrefix(s.Workspace)) || !strings.HasSuffix(key, ":batch") || raw == "" {
				continue
			}
			var node Node
			if json.Unmarshal([]byte(raw), &node) != nil || node.Generation == "" || node.BaseHash != base || node.Workspace != s.Workspace || node.Parent != head.Tail || node.From != head.Cursor || node.Through != node.From+1 || (head.Generation != "" && node.ParentGeneration != head.Generation) {
				continue
			}
			if next != "" {
				return head, head.Tail != ""
			}
			next, chosen = key, node
		}
		if next == "" {
			return head, head.Tail != ""
		}
		head.Tail, head.Generation, head.Cursor = next, chosen.Generation, chosen.Through
	}
}

// HasUnclaimed reports whether the journal holds records that are not in claimed.
func (s Snapshot) HasUnclaimed(claimed map[string]bool) bool {
	for key, value := range s.Values {
		if strings.HasPrefix(key, WorkspacePrefix(s.Workspace)) && value != "" && !claimed[key] {
			return true
		}
	}
	for key := range s.Errors {
		if strings.HasPrefix(key, WorkspacePrefix(s.Workspace)) {
			return true
		}
	}
	return false
}
