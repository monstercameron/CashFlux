// SPDX-License-Identifier: MIT

package backup

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/monstercameron/CashFlux/internal/workspace"
)

// EnvelopeSchemaVersion is the current full-backup envelope version. Bump it when
// the envelope shape changes.
const EnvelopeSchemaVersion = 1

// ErrNewer means that a newer version of CashFlux wrote a backup envelope.
var ErrNewer = errors.New("backup: written by a newer version of CashFlux")

// NewerEnvelope reports whether data declares a backup envelope schema version newer than this
// build supports. It reads only schemaVersion so a future format that changes other fields is
// still recognized as newer rather than damaged.
func NewerEnvelope(data []byte) bool {
	var header struct {
		SchemaVersion int `json:"schemaVersion"`
	}
	return json.Unmarshal(data, &header) == nil && header.SchemaVersion > EnvelopeSchemaVersion
}

// Appearance holds the device-local appearance side-state that lives outside the
// dataset (its own localStorage keys), so a full backup carries it too. Each field
// is the verbatim stored value (often itself JSON or a data URL); empty = absent.
type Appearance struct {
	Theme  string `json:"theme,omitempty"`
	Fonts  string `json:"fonts,omitempty"`
	Banner string `json:"banner,omitempty"`
	Prefs  string `json:"prefs,omitempty"`
}

// Envelope is the "back up everything" container: every workspace's dataset
// (verbatim JSON strings), the workspace registry value, and the appearance
// side-state. Unlike a single-workspace dataset export, it captures the whole
// install so a migration is lossless (L9). The values are opaque blobs; the app
// gathers/restores them from localStorage and this package frames + versions them.
type Envelope struct {
	SchemaVersion     int        `json:"schemaVersion"`
	Datasets          []string   `json:"datasets"`                    // each workspace's dataset JSON, verbatim
	WorkspaceRegistry string     `json:"workspaceRegistry,omitempty"` // the cashflux:workspaces value
	Appearance        Appearance `json:"appearance"`
}

// MarshalEnvelope serializes a full-backup envelope to indented JSON, stamping the
// current schema version.
func MarshalEnvelope(e Envelope) ([]byte, error) {
	e.SchemaVersion = EnvelopeSchemaVersion
	out, err := json.MarshalIndent(e, "", "  ")
	if err != nil {
		return nil, fmt.Errorf("backup: marshal envelope: %w", err)
	}
	return out, nil
}

// UnmarshalEnvelope parses a full-backup envelope and migrates it to the current
// schema. Unversioned data (version 0) is treated as the initial version; a
// version newer than supported is rejected rather than silently mishandled.
func UnmarshalEnvelope(data []byte) (Envelope, error) {
	if NewerEnvelope(data) {
		var header struct {
			SchemaVersion int `json:"schemaVersion"`
		}
		_ = json.Unmarshal(data, &header)
		return Envelope{}, fmt.Errorf("%w: envelope schema version %d is newer than supported version %d", ErrNewer, header.SchemaVersion, EnvelopeSchemaVersion)
	}
	var e Envelope
	if err := json.Unmarshal(data, &e); err != nil {
		return Envelope{}, fmt.Errorf("backup: unmarshal envelope: %w", err)
	}
	if e.SchemaVersion < 0 {
		return Envelope{}, fmt.Errorf("backup: invalid envelope schema version %d", e.SchemaVersion)
	}
	if e.SchemaVersion == 0 {
		e.SchemaVersion = 1
	}
	if e.SchemaVersion > EnvelopeSchemaVersion {
		return Envelope{}, fmt.Errorf("%w: envelope schema version %d is newer than supported version %d", ErrNewer, e.SchemaVersion, EnvelopeSchemaVersion)
	}
	if len(e.Datasets) == 0 {
		return Envelope{}, fmt.Errorf("backup: no workspace datasets")
	}
	for i, ds := range e.Datasets {
		if !strings.HasPrefix(strings.TrimSpace(ds), "{") || !json.Valid([]byte(ds)) {
			return Envelope{}, fmt.Errorf("backup: workspace dataset %d is unreadable", i+1)
		}
	}
	if e.WorkspaceRegistry == "" {
		if len(e.Datasets) != 1 {
			return Envelope{}, fmt.Errorf("backup: %d datasets without a workspace registry", len(e.Datasets))
		}
		return e, nil
	}
	var registry workspace.Registry
	if err := json.Unmarshal([]byte(e.WorkspaceRegistry), &registry); err != nil {
		return Envelope{}, fmt.Errorf("backup: unreadable workspace registry: %w", err)
	}
	if len(registry.Workspaces) != len(e.Datasets) || !registry.Has(registry.ActiveID) {
		return Envelope{}, fmt.Errorf("backup: workspace registry does not match its datasets")
	}
	seen := make(map[string]bool, len(registry.Workspaces))
	for _, w := range registry.Workspaces {
		if w.ID == "" || seen[w.ID] {
			return Envelope{}, fmt.Errorf("backup: invalid workspace ID in registry")
		}
		seen[w.ID] = true
	}
	return e, nil
}

// Registry returns the workspaces in the backup. It has none when the device had no list of them; the
// one dataset is then the household that was open.
func (e Envelope) Registry() workspace.Registry {
	var r workspace.Registry
	if json.Unmarshal([]byte(e.WorkspaceRegistry), &r) != nil {
		return workspace.Registry{}
	}
	return r
}

// Household returns the dataset of the workspace with the given id, or of the one that the backup
// opens when it does not have it. Datasets are in the order of the registry in the same backup, which
// can be another one than on the device that restores it. The envelope comes from UnmarshalEnvelope.
func (e Envelope) Household(id string) string {
	r := e.Registry()
	if !r.Has(id) {
		id = r.ActiveID
	}
	for i, w := range r.Workspaces {
		if w.ID == id && i < len(e.Datasets) {
			return e.Datasets[i]
		}
	}
	return e.Datasets[0]
}

// IsEnvelope reports whether data is a full-backup envelope (it has a datasets
// array) rather than a single-workspace dataset export, so an import can detect
// which it received and restore accordingly.
func IsEnvelope(data []byte) bool {
	var probe struct {
		Datasets *json.RawMessage `json:"datasets"`
	}
	if err := json.Unmarshal(data, &probe); err != nil {
		return false
	}
	return probe.Datasets != nil
}
