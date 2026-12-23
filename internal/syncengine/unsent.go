// SPDX-License-Identifier: MIT

package syncengine

import (
	"bytes"
	"encoding/json"
	"errors"

	"github.com/monstercameron/CashFlux/internal/store"
)

// maxUnsentBatches is how many saves an Unsent lists before it puts them together.
const maxUnsentBatches = 32

// Unsent is what this device saved and has not yet put into its outbox. It is written in one step with
// the household itself, so that a saved change is never one the other devices do not hear of: the
// outbox can only be written when the sign-in is confirmed, and that may be days later.
type Unsent struct {
	Batches []UnsentBatch `json:"batches,omitempty"`
}

// UnsentBatch is one save, or several that were put together.
type UnsentBatch struct {
	ID      string               `json:"id"`
	Changes []store.RecordChange `json:"changes,omitempty"`
	// Whole says that the whole household has to be sent, as it is saved when it is sent.
	Whole bool `json:"whole,omitempty"`
}

// wholeUnsent says that the whole household has to be sent, and nothing next to it.
func wholeUnsent(id string) Unsent {
	batch := UnsentBatch{ID: id, Whole: true}
	return Unsent{Batches: []UnsentBatch{batch}}
}

// ReadUnsent reads what String wrote. When it cannot be read, nobody knows what is missing on the
// other devices, so the whole household has to be sent.
func ReadUnsent(raw string) Unsent {
	if raw == "" {
		return Unsent{}
	}
	var u Unsent
	err := json.Unmarshal([]byte(raw), &u)
	for _, b := range u.Batches {
		if b.ID == "" || b.Whole == (len(b.Changes) > 0) {
			err = errors.New("syncengine: an unsent batch is invalid")
		}
	}
	if err != nil || len(u.Batches) == 0 {
		return wholeUnsent("unsent-" + HashBytes([]byte(raw)))
	}
	return u
}

// String is how it is saved, "" when nothing is unsent.
func (u Unsent) String() string {
	if len(u.Batches) == 0 {
		return ""
	}
	raw, err := json.Marshal(u)
	if err != nil { // a record that is no JSON; the household is saved without it
		raw, _ = json.Marshal(wholeUnsent(u.Batches[len(u.Batches)-1].ID))
	}
	return string(raw)
}

// With adds a save under a new id: its changes, or the whole household. The whole household is sent as
// it is then, so nothing else has to be listed next to it. A long list becomes one batch, but only
// while nobody is moving batches to the outbox, who would not find them again.
func (u Unsent) With(id string, changes []store.RecordChange, whole, moving bool) Unsent {
	if !whole && len(changes) == 0 {
		return u
	}
	for _, b := range u.Batches {
		whole = whole || b.Whole
	}
	if whole {
		return wholeUnsent(id)
	}
	batches := append(append([]UnsentBatch(nil), u.Batches...), UnsentBatch{ID: id, Changes: changes})
	if len(batches) > maxUnsentBatches && !moving {
		batches = together(id, batches)
	}
	return Unsent{Batches: batches}
}

// together makes one batch of several. A record that ended as it began needs two: when the app was
// closed while batches were moved, the others may know a part of them already, and only a step that
// goes back tells them how it ended.
func together(id string, batches []UnsentBatch) []UnsentBatch {
	var all, there, back []store.RecordChange
	first := map[RecordKey]store.RecordChange{}
	for _, b := range batches {
		for _, c := range b.Changes {
			key := RecordKey{Table: c.Table, ID: c.ID}
			if _, known := first[key]; !known {
				first[key] = c
			}
			all = append(all, c)
		}
	}
	for _, c := range flatten(all) {
		if bytes.Equal(c.Before, c.After) {
			step := first[RecordKey{Table: c.Table, ID: c.ID}]
			there = append(there, step)
			c.Before = step.After
		}
		back = append(back, c)
	}
	if len(there) == 0 {
		return []UnsentBatch{{ID: id, Changes: back}}
	}
	return []UnsentBatch{{ID: id + "-there", Changes: there}, {ID: id, Changes: back}}
}

// Without leaves out the batches that are in the outbox now.
func (u Unsent) Without(ids map[string]bool) Unsent {
	var left Unsent
	for _, b := range u.Batches {
		if !ids[b.ID] {
			left.Batches = append(left.Batches, b)
		}
	}
	return left
}
