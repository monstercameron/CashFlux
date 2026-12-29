// SPDX-License-Identifier: MIT

// Package syncengine implements CashFlux's pure, platform-independent v2
// BlobSync state machine, record-level change batching, conflict detection,
// durable checkpoint creation, and serialized push/pull orchestration.
//
// This package has zero syscall/js dependencies and unit-tests on native Go.
package syncengine

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/store"
)

// BatchFormatVersion is the wire schema version of a decrypted v2 ChangeBatch. It follows the version
// of a saved household, one behind it: a batch carries the same records, so a new field in them needs a
// new version here as well (#774). A device refuses the batches of a newer app and keeps its own changes
// until it is updated. Otherwise it would drop what it does not know and hand that on.
//
// Version 2 carries debts that were converted to one sign (#530). Version 1 is read as before.
const BatchFormatVersion = store.SchemaVersion - 1

// BatchKind distinguishes incremental record-change batches from full dataset
// snapshot replacements inside the v2 append-only change log.
type BatchKind string

const (
	BatchKindRecords  BatchKind = "records"
	BatchKindSnapshot BatchKind = "snapshot"
	// BatchKindMark has no records. It stands where a household was sealed with another passcode, so that
	// every device notices, see Engine.Reseal.
	BatchKindMark BatchKind = "mark"
)

// RecordKey uniquely identifies one row in the CashFlux SQLite schema.
type RecordKey struct {
	Table string `json:"table"`
	ID    string `json:"id"`
}

// String formats the key for deterministic sorting and diagnostics.
func (k RecordKey) String() string { return k.Table + "/" + k.ID }

// ChangeBatch is the decrypted payload carried inside one v2 BlobChange.Blob.
// Every batch is encrypted client-side before leaving the browser; the server
// only stores opaque ciphertext and assigns a monotonic gap-free sequence.
type ChangeBatch struct {
	Version      int                  `json:"v"`
	ChangeID     string               `json:"changeId"`
	WorkspaceID  string               `json:"workspaceId"`
	DeviceID     string               `json:"deviceId"`
	BaseSeq      int64                `json:"baseSeq"`
	Kind         BatchKind            `json:"kind"`
	Changes      []store.RecordChange `json:"changes,omitempty"`
	SnapshotJSON json.RawMessage      `json:"snapshotJson,omitempty"`
	CreatedAt    time.Time            `json:"createdAt"`
	// TwoDecimals are the units that the sender counts the amounts of Changes in. Version 1 does not say
	// so and kept every currency with two decimals that it did not know.
	TwoDecimals currency.Units `json:"twoDecimals,omitempty"`
	// Choice says what went when somebody chose this whole copy.
	Choice *Choice `json:"choice,omitempty"`
}

// units returns what the amounts of the changed records are counted in.
func (b ChangeBatch) units() currency.Units {
	if b.Version < 2 {
		return currency.OnceTwoDecimals()
	}
	return b.TwoDecimals
}

// unitsOf returns what the amounts of several batches are counted in. When they do not agree about a
// currency, the error is store.ErrOtherDecimals.
func unitsOf(batches []ChangeBatch) (currency.Units, error) {
	var two, own currency.Units
	for _, b := range batches {
		for _, code := range store.OnceTwoAmong(b.Changes) {
			if slices.Contains(b.units(), code) {
				two = two.With(code)
			} else {
				own = own.With(code)
			}
		}
	}
	for _, code := range own {
		if slices.Contains(two, code) {
			return nil, fmt.Errorf("%w: %s", store.ErrOtherDecimals, code)
		}
	}
	return two, nil
}

// Validate enforces structural invariants before encoding or applying a batch.
func (b ChangeBatch) Validate() error {
	if b.Kind == BatchKindMark {
		return nil
	}
	if b.Version > BatchFormatVersion {
		return ErrNewerApp
	}
	if b.Version < 1 {
		return fmt.Errorf("syncengine: unsupported batch version %d", b.Version)
	}
	if strings.TrimSpace(b.ChangeID) == "" {
		return errors.New("syncengine: batch changeId is required")
	}
	if strings.TrimSpace(b.WorkspaceID) == "" {
		return errors.New("syncengine: batch workspaceId is required")
	}
	if strings.TrimSpace(b.DeviceID) == "" {
		return errors.New("syncengine: batch deviceId is required")
	}
	if b.BaseSeq < 0 {
		return errors.New("syncengine: batch baseSeq cannot be negative")
	}
	switch b.Kind {
	case BatchKindRecords:
		if len(b.Changes) == 0 {
			return errors.New("syncengine: record batch requires at least one change")
		}
	case BatchKindSnapshot:
		if len(b.SnapshotJSON) == 0 || !json.Valid(b.SnapshotJSON) {
			return errors.New("syncengine: snapshot batch requires valid JSON")
		}
		if store.Newer(b.SnapshotJSON) {
			return ErrNewerApp
		}
	default:
		return fmt.Errorf("syncengine: unknown batch kind %q", b.Kind)
	}
	return nil
}

// Encode serializes a validated ChangeBatch into canonical JSON bytes ready
// for client-side encryption.
func (b ChangeBatch) Encode() ([]byte, error) {
	if b.Version == 0 {
		b.Version = BatchFormatVersion
	}
	if b.Kind == BatchKindRecords && len(b.Changes) > 0 {
		b.Changes = store.CoalesceChanges(b.Changes)
	}
	if err := b.Validate(); err != nil {
		return nil, err
	}
	raw, err := json.Marshal(b)
	if err != nil {
		return nil, fmt.Errorf("syncengine: encode batch: %w", err)
	}
	return raw, nil
}

// DecodeChangeBatch parses and validates a decrypted v2 ChangeBatch payload.
func DecodeChangeBatch(raw []byte) (ChangeBatch, error) {
	var b ChangeBatch
	if err := json.Unmarshal(raw, &b); err != nil {
		return ChangeBatch{}, fmt.Errorf("syncengine: decode batch: %w", err)
	}
	if err := b.Validate(); err != nil {
		return ChangeBatch{}, err
	}
	return b, nil
}

// TouchedKeys returns the sorted, deduplicated set of record keys touched by a
// slice of RecordChanges.
func TouchedKeys(changes []store.RecordChange) []RecordKey {
	if len(changes) == 0 {
		return nil
	}
	seen := make(map[RecordKey]struct{}, len(changes))
	out := make([]RecordKey, 0, len(changes))
	for _, c := range changes {
		k := RecordKey{Table: c.Table, ID: c.ID}
		if _, ok := seen[k]; ok {
			continue
		}
		seen[k] = struct{}{}
		out = append(out, k)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Table != out[j].Table {
			return out[i].Table < out[j].Table
		}
		return out[i].ID < out[j].ID
	})
	return out
}
