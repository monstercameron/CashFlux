// SPDX-License-Identifier: MIT

// Package checkpoint manages the pre-operation safety-checkpoint ring (#55):
// before a risky bulk operation (an import, apply-all-rules, bulk delete /
// recategorize, cover-all, an allocation apply) the app snapshots the whole
// dataset into a small capped ring so the operation can be rolled back in one
// click even after the session's undo stack is gone.
//
// This package is pure bookkeeping over the ring's INDEX — the snapshot blobs
// themselves are stored by the caller (browser IndexedDB on wasm), keyed by
// checkpoint ID. Keeping index policy here makes the drop-oldest and JSON
// round-trip behavior natively testable.
package checkpoint

import (
	"encoding/json"
	"time"
)

// Checkpoint describes one saved pre-operation snapshot. The dataset blob is
// stored separately under the checkpoint's ID; Size records the blob's byte
// length for display.
type Checkpoint struct {
	ID    string    `json:"id"`
	At    time.Time `json:"at"`
	Label string    `json:"label"`
	Size  int       `json:"size"`
	// Repair names the repair of saved data that this is the original for (rule 11 of
	// docs/adr/0002-money.md). Such a checkpoint stays until a person deletes it or a newer original
	// of the same takes its place, and does not count towards the cap.
	Repair string `json:"repair,omitempty"`
	// Slot identifies a single conflict side (for example "conflict:<id>" or "server:<id>") so
	// repeated tries of the same conflict replace only that conflict's earlier copy without
	// disturbing distinct conflicts or earlier safety copies.
	Slot string `json:"slot,omitempty"`
}

// MaxEntries caps the ring: five checkpoints cover a realistic string of risky
// operations without letting whole-dataset blobs accumulate in browser storage.
const MaxEntries = 5

// replacesSameSlot reports legacy unslotted conflict labels that represent one side of an active
// sync conflict.
func replacesSameSlot(label string) bool {
	return label == "conflict" || label == "server"
}

// Push appends cp to the index (oldest-first order) and enforces the cap,
// dropping the oldest entries beyond max. Originals of a repair are neither dropped nor
// counted. Entries with a Slot replace only an earlier entry with the same Slot; legacy
// unslotted sync-conflict copies ("conflict" and "server") replace only an earlier unslotted copy
// with the same label. It returns the kept index and the dropped entries so the caller can delete
// their stored blobs. The input slice is never mutated; max values below 1 are treated as 1.
func Push(index []Checkpoint, cp Checkpoint, max int) (kept, dropped []Checkpoint) {
	if max < 1 {
		max = 1
	}
	kept = make([]Checkpoint, 0, len(index)+1)
	switch {
	case cp.Repair == "" && cp.Slot != "":
		for _, c := range index {
			if c.Repair == "" && c.Slot == cp.Slot {
				dropped = append(dropped, c)
				continue
			}
			kept = append(kept, c)
		}
	case cp.Repair == "" && replacesSameSlot(cp.Label):
		for _, c := range index {
			if c.Repair == "" && c.Slot == "" && c.Label == cp.Label {
				dropped = append(dropped, c)
				continue
			}
			kept = append(kept, c)
		}
	default:
		kept = append(kept, index...)
	}
	kept = append(kept, cp)
	over := -max
	for _, c := range kept {
		if c.Repair == "" {
			over++
		}
	}
	all := kept
	kept = kept[:0:0]
	for _, c := range all {
		if over > 0 && c.Repair == "" {
			dropped = append(dropped, c)
			over--
			continue
		}
		kept = append(kept, c)
	}
	return kept, dropped
}

// Remove deletes the checkpoint with the given ID from the index, returning
// the new index and whether it was found. The input slice is never mutated.
func Remove(index []Checkpoint, id string) ([]Checkpoint, bool) {
	out := make([]Checkpoint, 0, len(index))
	found := false
	for _, c := range index {
		if c.ID == id {
			found = true
			continue
		}
		out = append(out, c)
	}
	return out, found
}

// Find returns the checkpoint with the given ID and whether it exists.
func Find(index []Checkpoint, id string) (Checkpoint, bool) {
	for _, c := range index {
		if c.ID == id {
			return c, true
		}
	}
	return Checkpoint{}, false
}

// EncodeIndex serializes the index for storage ("" for an empty index).
func EncodeIndex(index []Checkpoint) string {
	if len(index) == 0 {
		return ""
	}
	b, err := json.Marshal(index)
	if err != nil {
		return ""
	}
	return string(b)
}

// DecodeIndex parses a stored index; malformed or empty input yields nil so a
// corrupt index degrades to "no checkpoints" instead of an error state.
func DecodeIndex(raw string) []Checkpoint {
	if raw == "" {
		return nil
	}
	var out []Checkpoint
	if err := json.Unmarshal([]byte(raw), &out); err != nil {
		return nil
	}
	return out
}

// SameDay reports whether a and b fall on the same calendar day in b's time zone.
func SameDay(a, b time.Time) bool {
	if a.IsZero() || b.IsZero() {
		return false
	}
	ay, am, ad := a.In(b.Location()).Date()
	by, bm, bd := b.Date()
	return ay == by && am == bm && ad == bd
}
