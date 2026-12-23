// SPDX-License-Identifier: MIT

// Package saved is how a household lies on the device: the names it is kept under, the checkpoint with
// the whole household, the journal of what changed since then, and how both are read again when one of
// them is damaged. The current app and the new one write and read it through this package, so that each
// opens what the other has saved.
//
// It has no storage of its own. What it is given is already decrypted, and encrypting what it returns
// is up to the caller.
package saved

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"

	"github.com/monstercameron/CashFlux/internal/store"
	"github.com/monstercameron/CashFlux/internal/workspace"
)

// The names under which the open household is kept.
const (
	DatasetKey    = "cashflux:dataset"
	GenerationKey = "cashflux:dataset:gen"
	HeadKey       = "cashflux:dataset:head"
	RecordPrefix  = "cashflux:dataset:record:"
	BackupKey     = "cashflux:dataset:checkpoint-backup"
	OwnerKey      = "cashflux:dataset-owner"
	WorkspacesKey = "cashflux:workspaces"
	// RecoveryPrefix is followed by an id. There lie the copies of what had to be repaired.
	RecoveryPrefix = "cashflux:journal-recovery:"
)

// DefaultWorkspace is the workspace of a device that never had a second one.
const DefaultWorkspace = "default"

// JournalLimit is how many records the journal holds before a whole checkpoint replaces it.
const JournalLimit = 128

// ErrNoCheckpoint means that neither the household nor its backup can be read.
var ErrNoCheckpoint = errors.New("no authenticated dataset checkpoint is readable")

// NeedsCheckpoint reports whether the next save writes the whole household instead of its changes.
func NeedsCheckpoint(initialized, forced bool, journalRecords int) bool {
	return !initialized || forced || journalRecords >= JournalLimit
}

// Checkpoint wraps an exported household. It carries a future dataset schema at the outer level: older
// app bundles must quarantine it instead of opening the older base beneath a journal they do not
// understand and overwriting saved edits. A generation of "" is left out, as in earlier versions.
func Checkpoint(dataset []byte, generation string) string {
	return checkpoint(store.SchemaVersion, dataset, generation)
}

// checkpoint is Checkpoint as the version with this form of the household writes it.
func checkpoint(version int, dataset []byte, generation string) string {
	metadata := ""
	if generation != "" {
		raw, _ := json.Marshal(generation)
		metadata = `,"generation":` + string(raw)
	}
	return `{"schemaVersion":` + strconv.Itoa(version+1) + `,"cashfluxRecordCheckpoint":1` + metadata + `,"dataset":` + string(dataset) + `}`
}

// Generation returns the generation in which a checkpoint was written, or "" if it does not say.
func Generation(raw string) string {
	var metadata struct {
		Generation string `json:"generation"`
	}
	_ = json.Unmarshal([]byte(raw), &metadata)
	return metadata.Generation
}

// Dataset returns the exported household inside a checkpoint, and whether there was a checkpoint around
// it. A plain export comes back as it is.
func Dataset(raw []byte) ([]byte, bool, error) {
	var header struct {
		Version int             `json:"cashfluxRecordCheckpoint"`
		Schema  int             `json:"schemaVersion"`
		Dataset json.RawMessage `json:"dataset"`
	}
	if err := json.Unmarshal(raw, &header); err != nil {
		return nil, false, fmt.Errorf("read dataset checkpoint: %w", err)
	}
	if header.Version == 0 {
		return raw, false, nil
	}
	// Schema is a compatibility ceiling, not an exact version check. Checkpoints
	// written before an additive dataset schema bump carry the then-current
	// ceiling and remain safe to unwrap: the inner Dataset is independently
	// migrated by store.Import. A larger ceiling still means this build may be
	// too old to understand the journal and must fail closed.
	if header.Version > 1 || header.Schema > store.SchemaVersion+1 {
		return nil, true, fmt.Errorf("read dataset checkpoint: %w", store.ErrNewer)
	}
	if header.Version != 1 || header.Schema <= 0 || len(header.Dataset) == 0 {
		return nil, true, fmt.Errorf("unsupported record checkpoint")
	}
	return header.Dataset, true, nil
}

// Newer reports whether a newer version wrote a household, as an export or with the checkpoint around it.
func Newer(raw string) bool {
	data, _, err := Dataset([]byte(raw))
	return errors.Is(err, store.ErrNewer) || err == nil && store.Newer(data)
}

// Hash is the fingerprint by which a journal names its checkpoint and its workspace.
func Hash(raw string) string { return fmt.Sprintf("%x", sha256.Sum256([]byte(raw))) }

// Backup is the second copy of a checkpoint. It says which workspace and which account it belongs to, so
// that it never stands in for another household.
type Backup struct {
	Workspace  string `json:"workspace"`
	Checkpoint string `json:"checkpoint"`
	Owner      string `json:"owner,omitempty"`
}

// Encode returns the text of b.
func (b Backup) Encode() string {
	raw, _ := json.Marshal(b)
	return string(raw)
}

// Workspace returns the workspace that is open according to the saved list of workspaces.
func Workspace(raw string) (string, error) {
	var registry workspace.Registry
	if raw != "" {
		if err := json.Unmarshal([]byte(raw), &registry); err != nil {
			return "", fmt.Errorf("read saved workspace: %w", err)
		}
	}
	if registry.ActiveID != "" {
		return registry.ActiveID, nil
	}
	return DefaultWorkspace, nil
}
