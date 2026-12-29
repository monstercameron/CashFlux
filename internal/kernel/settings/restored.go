// SPDX-License-Identifier: MIT

package settings

import (
	"encoding/json"
	"time"

	"github.com/monstercameron/CashFlux/internal/plainname"
)

// restoredKey is the saved value that says which backup or kept copy was put in place of the household. It
// goes to the other devices with the household, so that they can say why it looks different.
const restoredKey = "cashflux:restored"

// Restored is what is known about a backup or a kept copy that was put in place of the household.
type Restored struct {
	// At is when that happened, and Made when the backup was made. Made is zero when the file does not say.
	At   time.Time `json:"at"`
	Made time.Time `json:"made,omitzero"`
	// Device is the name of the device where it happened, or empty when nobody knows it.
	Device string `json:"device,omitempty"`
	// Here says that it happened on this device.
	Here bool `json:"-"`
}

// IsRestored reports whether name is the saved value that NoteRestored writes. It is no setting that a person
// made, so nothing compares or counts it.
func IsRestored(name string) bool { return name == restoredKey }

// NoteRestored writes r into the saved values of a household that takes the place of another. Without a time
// it takes the note out.
func NoteRestored(values map[string]string, r Restored) {
	delete(values, restoredKey)
	if raw, err := json.Marshal(r); err == nil && !r.At.IsZero() {
		values[restoredKey] = string(raw)
	}
}

// RestoredSince returns the backup that one side of a question has and the other does not, the later one when
// each has one of its own. It is empty when there is none.
func RestoredSince(here, there map[string]string) Restored {
	ours, theirs := restoredIn(here), restoredIn(there)
	switch {
	case ours == theirs:
		return Restored{}
	case ours.At.Before(theirs.At):
		return theirs
	}
	ours.Here = true
	return ours
}

func restoredIn(values map[string]string) Restored {
	var out Restored
	if json.Unmarshal([]byte(values[restoredKey]), &out) != nil {
		return Restored{}
	}
	out.At, out.Made, out.Device = out.At.UTC(), out.Made.UTC(), plainname.Clean(out.Device)
	return out
}
