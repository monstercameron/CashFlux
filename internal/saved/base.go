// SPDX-License-Identifier: MIT

package saved

import (
	"encoding/json"
	"fmt"
	"slices"

	"github.com/monstercameron/CashFlux/internal/store"
)

// Base is what lies on the device under the next save of a window.
type Base struct {
	Workspace  string
	Owner      string
	Generation string
	// Checkpoint and Head are the texts as they were read or written.
	Checkpoint string
	Head       string
	// Journal has every key that the changes since the checkpoint occupy.
	Journal []string
	// Wrapped says that the household is a checkpoint of this version, so that a journal can follow it.
	// Behind one of an earlier version, that version would open the records of this one without a word,
	// and nothing would say how they were written.
	Wrapped bool

	hash string
	head Head
}

// Save is one save: what is written, what has to be on the device still for it to be written, and what
// lies there afterwards.
type Save struct {
	Values   map[string]string
	Expected map[string]string
	Next     Base
}

// BaseOf reads what the next save builds on. A head that does not belong to the checkpoint counts as
// none. If the journal cannot be read, the base is returned with the error and without its keys.
func BaseOf(workspace string, values map[string]string, read func(string) (string, bool, error)) (Base, error) {
	b := Base{Workspace: workspace, Owner: values[OwnerKey], Generation: values[GenerationKey], Checkpoint: values[DatasetKey], Head: values[HeadKey]}
	b.hash = Hash(b.Checkpoint)
	_ = json.Unmarshal([]byte(b.Head), &b.head)
	if b.head.Generation != b.Generation || b.head.BaseHash != b.hash || b.head.Workspace != workspace {
		b.head = Head{}
	}
	dataset, wrapped, err := Dataset([]byte(b.Checkpoint))
	b.Wrapped = wrapped && err == nil && !store.WrittenBefore(dataset)
	b.Journal, err = JournalKeys(b.head, workspace, read)
	return b, err
}

// Replaced returns b after this window itself has put another checkpoint in its place. The keys of the
// old journal stay known, so that the next whole save clears them.
func (b Base) Replaced(checkpoint, generation string) Base {
	b.Checkpoint, b.Generation, b.Head = checkpoint, generation, ""
	b.hash, b.head = Hash(checkpoint), Head{}
	return b
}

// NeedsWhole reports whether the next save writes the whole household instead of its changes.
func (b Base) NeedsWhole(initialized, forced bool) bool {
	return NeedsCheckpoint(initialized, forced, len(b.Journal))
}

// Whole returns the save that writes the whole household and clears the journal.
func (b Base) Whole(dataset []byte, generation string) Save {
	values := Whole(b.Workspace, b.Owner, generation, dataset, b.Journal)
	next := b.Replaced(values[DatasetKey], generation)
	next.Journal, next.Wrapped = nil, true
	return Save{Values: values, Expected: b.expected(), Next: next}
}

// Changes returns the save that adds records to the journal. pause is called after every 32 of them, so
// that a browser can draw in between.
func (b Base) Changes(records []store.RecordChange, generation string, pause func()) (Save, error) {
	prefix := WorkspacePrefix(b.Workspace) + generation + ":"
	node := Node{Parent: b.head.Tail, Generation: generation, ParentGeneration: b.Generation, BaseHash: b.hash, Workspace: b.Workspace, From: b.head.Cursor, Through: b.head.Cursor + 1}
	values := make(map[string]string, len(records)+3)
	for _, record := range records {
		key := fmt.Sprintf("%s%d", prefix, len(node.Keys))
		encoded, err := json.Marshal(record)
		if err != nil {
			return Save{}, fmt.Errorf("write a changed record: %w", err)
		}
		values[key] = withSum(encoded)
		node.Keys = append(node.Keys, key)
		if len(node.Keys)%32 == 0 {
			pause()
		}
	}
	tail := prefix + "batch"
	encoded, err := json.Marshal(node)
	if err != nil {
		return Save{}, fmt.Errorf("write the list of changed records: %w", err)
	}
	values[tail] = withSum(encoded)
	next := b
	next.head = Head{Version: 1, Workspace: b.Workspace, BaseHash: b.hash, Generation: generation, Tail: tail, Cursor: node.Through}
	if encoded, err = json.Marshal(next.head); err != nil {
		return Save{}, fmt.Errorf("write the head of the journal: %w", err)
	}
	next.Head, next.Generation = string(encoded), generation
	next.Journal = append(append(slices.Clone(b.Journal), node.Keys...), tail)
	values[HeadKey], values[GenerationKey] = next.Head, generation
	return Save{Values: values, Expected: b.expected(), Next: next}, nil
}

func (b Base) expected() map[string]string {
	return map[string]string{GenerationKey: b.Generation, DatasetKey: b.Checkpoint, HeadKey: b.Head, OwnerKey: b.Owner}
}
