// SPDX-License-Identifier: MIT

package workflow

import (
	"bytes"
	"encoding/json"
)

// stored is a workflow in its stored form.
type stored Workflow

// UnmarshalJSON reads a stored workflow. One of which only the id can be read comes back Damaged
// instead of as an error, because that error would stop everything that looks at workflows, adding a
// purchase too.
func (w *Workflow) UnmarshalJSON(raw []byte) error {
	var whole stored
	err := json.Unmarshal(raw, &whole)
	if err == nil {
		*w = Workflow(whole)
		return nil
	}
	var parts struct{ ID, Name json.RawMessage }
	if json.Unmarshal(raw, &parts) != nil {
		return err
	}
	out := Workflow{unread: bytes.Clone(raw)}
	if json.Unmarshal(parts.ID, &out.ID) != nil || out.ID == "" {
		return err
	}
	if json.Unmarshal(parts.Name, &out.Name) != nil {
		out.Name = ""
	}
	*w = out
	return nil
}

// MarshalJSON writes a damaged workflow back as it was found.
func (w Workflow) MarshalJSON() ([]byte, error) {
	if w.Damaged() {
		return w.unread, nil
	}
	return json.Marshal(stored(w))
}

// Damaged reports whether only the id of a workflow could be read, and perhaps its name. It is off, has
// no actions, and all that can be done with it is to delete it.
func (w Workflow) Damaged() bool { return w.unread != nil }
