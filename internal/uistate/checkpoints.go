// SPDX-License-Identifier: MIT

//go:build js && wasm

package uistate

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/monstercameron/CashFlux/internal/appstate"
	"github.com/monstercameron/CashFlux/internal/browserstore"
	"github.com/monstercameron/CashFlux/internal/checkpoint"
	"github.com/monstercameron/CashFlux/internal/device"
	"github.com/monstercameron/CashFlux/internal/id"
	"github.com/monstercameron/CashFlux/internal/kernel/settings"
	"github.com/monstercameron/CashFlux/internal/store"
)

// Pre-operation safety checkpoints (#55): before a risky bulk operation the
// caller snapshots the whole dataset (the redacted export — the same blob the
// autosave writes, so the AI key never lands in browser storage) into a small
// capped ring in the browser store. Blobs live OUTSIDE the SQLite dataset for
// the same reason the workspace registry does (kvbridge.go): a dataset can't
// usefully contain rollback copies of itself — each export would swallow the
// previous checkpoints and balloon.

const (
	ckptIndexKey   = "cashflux:checkpoints"
	ckptBlobPrefix = "cashflux:checkpoint-data:"
)

// IsCheckpointKey reports whether a key of the browser store belongs to the copies.
func IsCheckpointKey(key string) bool {
	return key == ckptIndexKey || strings.HasPrefix(key, ckptBlobPrefix)
}

var checkpointCommit = browserstore.SetSecureBatch

// SetCheckpointCommitForTest replaces the checkpoint storage callback so WASM
// integration tests can hold or fail a commit. The returned function restores
// the previous callback and should be deferred immediately by the test.
func SetCheckpointCommitForTest(commit func(values, expected map[string]string, done func(error))) func() {
	previous := checkpointCommit
	if commit == nil {
		checkpointCommit = browserstore.SetSecureBatch
	} else {
		checkpointCommit = commit
	}
	return func() { checkpointCommit = previous }
}

// Checkpoints returns the saved checkpoint ring, oldest-first.
func Checkpoints() []checkpoint.Checkpoint {
	return checkpoint.DecodeIndex(browserstore.GetString(ckptIndexKey))
}

// SaveCheckpoint starts a snapshot under the given plain-English label and
// returns its pending ID ("" on export failure). Returning an ID does not mean
// the write committed. Oldest checkpoints beyond the ring cap are evicted.
//
// Deprecated: use SaveCheckpointThen and wait for durable success before a risky
// operation, including imports that associate a rollback checkpoint with changes.
func SaveCheckpoint(label string) string {
	app := appstate.Default
	if app == nil {
		return ""
	}
	data, err := app.ExportJSON()
	if err != nil {
		app.Log().Error("checkpoint: export failed", "err", err)
		return ""
	}
	cp := checkpoint.Checkpoint{ID: id.New(), At: time.Now(), Label: label, Size: len(data)}
	kept, dropped := checkpoint.Push(Checkpoints(), cp, checkpoint.MaxEntries)
	for _, d := range dropped {
		browserstore.Remove(ckptBlobPrefix + d.ID)
	}
	browserstore.Set(ckptBlobPrefix+cp.ID, string(data))
	browserstore.Set(ckptIndexKey, checkpoint.EncodeIndex(kept))
	return cp.ID
}

// SaveCheckpointThen commits the snapshot and index atomically before returning
// its ID through done. Callers must begin the protected operation only when err
// is nil. Unlike SaveCheckpoint's pending handle, this callback is a save receipt.
func SaveCheckpointThen(label string, done func(checkpointID string, err error)) {
	saveCheckpoint(Original{Label: label}, done)
}

// ErrCopyOutdated says that something was saved while a copy was made, so that the copy is not what is
// about to be repaired. It has been removed again.
var ErrCopyOutdated = errors.New("checkpoint: the household changed while its copy was saved")

// Original says what a copy is for that is made before saved data is repaired.
type Original struct {
	Label string
	// Repair names the repair. The copy stays until a person deletes it, or until a newer one with
	// the same Repair has what it has. So there is one copy of each state, however often somebody
	// restores one and has it repaired again.
	Repair string
	// Latest replaces every earlier copy with the same Repair, for a repair that goes on in small
	// steps.
	Latest bool
}

// SaveOriginalThen is SaveCheckpointThen for the copy that is made before saved data is repaired. It
// succeeds only when the open household is still exactly what the copy holds.
func SaveOriginalThen(original Original, done func(checkpointID string, err error)) {
	app := appstate.Default
	var revision uint64
	if app != nil {
		revision = app.Rev()
	}
	saveCheckpoint(original, func(id string, err error) {
		if err == nil && (appstate.Default != app || app.Rev() != revision) {
			DeleteCheckpoint(id)
			id, err = "", ErrCopyOutdated
		}
		done(id, err)
	})
}

func saveCheckpoint(what Original, done func(checkpointID string, err error)) {
	finish := func(id string, err error) {
		if done != nil {
			done(id, err)
		}
	}
	app := appstate.Default
	if app == nil {
		finish("", errors.New("checkpoint: no household is open"))
		return
	}
	data, err := app.ExportJSON()
	if err != nil {
		finish("", err)
		return
	}
	previous := browserstore.GetString(ckptIndexKey)
	index := checkpoint.DecodeIndex(previous)
	var replaced []checkpoint.Checkpoint
	for _, old := range index {
		if what.Repair != "" && old.Repair == what.Repair &&
			(what.Latest || store.SameRecords([]byte(browserstore.GetString(ckptBlobPrefix+old.ID)), data)) {
			replaced = append(replaced, old)
		}
	}
	for _, old := range replaced {
		index, _ = checkpoint.Remove(index, old.ID)
	}
	cp := checkpoint.Checkpoint{ID: id.New(), At: time.Now(), Label: what.Label, Size: len(data), Repair: what.Repair}
	kept, dropped := checkpoint.Push(index, cp, checkpoint.MaxEntries)
	checkpointCommit(map[string]string{
		ckptBlobPrefix + cp.ID: string(data), ckptIndexKey: checkpoint.EncodeIndex(kept),
	}, map[string]string{ckptIndexKey: previous}, func(err error) {
		if err != nil {
			app.Log().Error("checkpoint commit failed", "err", err)
			finish("", err)
			return
		}
		// Eviction happens after the new snapshot is durable. A failed cleanup
		// may retain an old encrypted blob, but cannot destroy the new checkpoint.
		for _, old := range append(dropped, replaced...) {
			browserstore.Remove(ckptBlobPrefix + old.ID)
		}
		finish(cp.ID, nil)
	})
}

// SaveWholeCheckpointThen stores a copy that has everything the open household has when done is called:
// a copy during which something changed is deleted and made anew, up to three times. whole is false when
// that did not work. goOn is asked each time a copy is finished; when it returns false, for example because
// another household was opened, done is not called.
func SaveWholeCheckpointThen(label string, goOn func() bool, done func(whole bool)) {
	app := appstate.Default
	if app == nil {
		done(false)
		return
	}
	var try func(left int)
	try = func(left int) {
		revision := app.Rev()
		SaveCheckpointThen(label, func(id string, err error) {
			changed := app.Rev() != revision
			if err == nil && changed {
				DeleteCheckpoint(id)
			}
			switch {
			case !goOn():
			case err == nil && changed && left > 0:
				try(left - 1)
			default:
				done(err == nil && !changed)
			}
		})
	}
	try(3)
}

// HasCheckpoint reports whether cpID is still in the ring (its blob restorable).
func HasCheckpoint(cpID string) bool {
	if cpID == "" {
		return false
	}
	_, ok := checkpoint.Find(Checkpoints(), cpID)
	return ok
}

// RestoreCheckpoint replaces the live dataset with the snapshot saved under
// cpID and reports success. When it fails, why is the text for the person. The
// checkpoint itself is kept (a restore you can re-restore), and the UI
// re-renders + persists.
func RestoreCheckpoint(cpID string) (why string, ok bool) {
	app := appstate.Default
	if app == nil {
		return T("ckpt.restoreErr"), false
	}
	blob, ok := browserstore.Get(ckptBlobPrefix + cpID)
	if !ok || blob == "" {
		return T("ckpt.restoreErr"), false
	}
	if err := app.ImportFile([]byte(blob)); err != nil {
		app.Log().Error("checkpoint: restore failed", "err", err)
		return ReplaceFailure(err, T("ckpt.restoreErr")), false
	}
	BumpDataRevision()
	RequestPersist()
	return "", true
}

// ReplaceFailure returns why another household was not put in place: text, unless err is about who may
// do that.
func ReplaceFailure(err error, text string) string {
	switch {
	case errors.Is(err, appstate.ErrReadOnly):
		return T("replace.viewing")
	case errors.Is(err, appstate.ErrMembersChange):
		return T("replace.members")
	case errors.Is(err, appstate.ErrSampleMembers):
		return T("replace.sampleMembers")
	}
	return text
}

// DeleteCheckpoint removes one checkpoint (index entry + blob).
func DeleteCheckpoint(cpID string) {
	idx, found := checkpoint.Remove(Checkpoints(), cpID)
	if !found {
		return
	}
	browserstore.Remove(ckptBlobPrefix + cpID)
	browserstore.Set(ckptIndexKey, checkpoint.EncodeIndex(idx))
}

// DailySyncCopyPlan holds the storage writes and preconditions produced by
// device.Device.KeepDailySyncCopy so the caller can commit them in the same
// atomic transaction as the combined household.
type DailySyncCopyPlan struct {
	Values   map[string]string
	Expected map[string]string
}

type planDrawer struct {
	read   map[string]string
	writes map[string]string
}

func (p *planDrawer) Get(name string) (string, error) {
	raw, _, err := browserstore.GetSecure(name)
	if err != nil {
		return "", err
	}
	if name == ckptIndexKey {
		if p.read == nil {
			p.read = make(map[string]string)
		}
		p.read[name] = raw
	}
	return raw, nil
}

func (p *planDrawer) Set(values map[string]string) error {
	p.writes = values
	return nil
}

// PlanDailySyncCopy runs device.Device.KeepDailySyncCopy against the current
// browser store without writing yet, returning nil when the household is empty
// or today's safety copy already exists.
func PlanDailySyncCopy(ctx context.Context, app *appstate.App, localJSON []byte) (*DailySyncCopyPlan, error) {
	if app == nil {
		return nil, errors.New("checkpoint: no household is open")
	}
	drawer := &planDrawer{}
	if err := device.New(app, device.Options{Drawer: drawer}).KeepDailySyncCopy(ctx, localJSON); err != nil {
		return nil, err
	}
	if len(drawer.writes) == 0 {
		return nil, nil
	}
	return &DailySyncCopyPlan{Values: drawer.writes, Expected: drawer.read}, nil
}

// PlanReplacedSyncCopy checks whether incomingJSON would remove or turn back records in
// beforeJSON. When it would, it runs device.Device.KeepReplacedSyncCopy without writing yet
// (even if today's daily sync copy already exists). When nothing would be removed or turned
// back, it returns (0, nil, nil).
func PlanReplacedSyncCopy(ctx context.Context, app *appstate.App, beforeJSON, incomingJSON []byte) (int, *DailySyncCopyPlan, error) {
	if app == nil {
		return 0, nil, errors.New("checkpoint: no household is open")
	}
	replaced, err := store.ReplacedRecordCount(beforeJSON, incomingJSON)
	if err != nil {
		return 0, nil, err
	}
	if replaced == 0 {
		return 0, nil, nil
	}
	drawer := &planDrawer{}
	if err := device.New(app, device.Options{Drawer: drawer}).KeepReplacedSyncCopy(ctx, beforeJSON, replaced); err != nil {
		return 0, nil, err
	}
	if len(drawer.writes) == 0 {
		return 0, nil, nil
	}
	return replaced, &DailySyncCopyPlan{Values: drawer.writes, Expected: drawer.read}, nil
}

// CheckpointLabel returns the display label for a saved checkpoint, localizing
// daily and replaced sync safety copies created by device.Device.
func CheckpointLabel(cp checkpoint.Checkpoint) string {
	switch cp.Label {
	case string(settings.CopySync):
		return T("ckpt.beforeSync")
	case string(settings.CopyReplaced):
		return T("ckpt.beforeReplaced")
	}
	return cp.Label
}
