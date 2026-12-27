// SPDX-License-Identifier: MIT

package artifacts

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"

	"github.com/monstercameron/CashFlux/internal/domain"
)

// PlacesKey is the saved value in which a device notes its Places. It belongs to the device, so it is in
// no file and is not synced.
const PlacesKey = "cashflux:files:places"

// Place is what a device knows about a file whose contents it does not have.
type Place string

const (
	// Unsure means that nothing is noted: the contents are on another device or lost.
	Unsure Place = ""
	// WasHere means that this device had the contents, so they are lost here.
	WasHere Place = "h"
	// CameAlone means that the record came by sync and the contents have not been here since. Sync never
	// carries contents, so they are on another device.
	CameAlone Place = "s"
)

// Places is what a device has noted, by a mark of each file. The marks are no IDs: whatever is saved on the
// device and names a file by its ID keeps the contents from being tidied up. The zero value has nothing in
// it. Notes stay when a record is deleted, because it can come back.
type Places map[string]Place

// ReadPlaces returns what Text has written. What cannot be read counts as nothing noted.
func ReadPlaces(saved string) Places {
	out := Places{}
	if json.Unmarshal([]byte(saved), &out) != nil || out == nil {
		return Places{}
	}
	return out
}

// Text returns p as it is saved.
func (p Places) Text() string {
	out, err := json.Marshal(map[string]Place(p))
	if err != nil { // not with a map of texts
		return "{}"
	}
	return string(out)
}

func markOf(fileID string) string {
	sum := sha256.Sum256([]byte(fileID))
	return hex.EncodeToString(sum[:6])
}

// Of returns what is noted of a file.
func (p Places) Of(fileID string) Place { return p[markOf(fileID)] }

// Note notes place for a file and reports whether that is new.
func (p Places) Note(fileID string, place Place) bool {
	mark := markOf(fileID)
	if p[mark] == place {
		return false
	}
	p[mark] = place
	return true
}

// Came notes the files that sync brings and that are not in before. It reports whether something is new.
func (p Places) Came(before, files []domain.Artifact) bool {
	known := make(map[string]bool, len(before))
	for _, file := range before {
		known[file.ID] = true
	}
	changed := false
	for _, file := range files {
		if !known[file.ID] && KeepsFile(file) && !Carries(file) {
			changed = p.Note(file.ID, CameAlone) || changed
		}
	}
	return changed
}
