// SPDX-License-Identifier: MIT

//go:build js && wasm

package app

import (
	"context"
	"time"

	"github.com/monstercameron/CashFlux/internal/appstate"
	"github.com/monstercameron/CashFlux/internal/browserstore"
	"github.com/monstercameron/CashFlux/internal/conflictcheckpoint"
	"github.com/monstercameron/CashFlux/internal/store"
	"github.com/monstercameron/CashFlux/internal/syncengine"
	"github.com/monstercameron/CashFlux/internal/uistate"
)

// v2UnsentKeyPrefix is where the saved changes stand that are not in the outbox yet, for each account
// and workspace. See syncengine.Unsent.
const v2UnsentKeyPrefix = "cashflux:v2:unsent:"

var unsent = syncengine.UnsentBook{
	Read: func(scope conflictcheckpoint.Scope) (string, error) {
		raw, _, err := browserstore.GetSecure(v2ScopeKey(v2UnsentKeyPrefix, scope))
		return raw, err
	},
	Replace: func(scope conflictcheckpoint.Scope, old, next string) error {
		key, done := v2ScopeKey(v2UnsentKeyPrefix, scope), make(chan error, 1)
		browserstore.SetSecureBatch(map[string]string{key: next}, map[string]string{key: old}, func(err error) { done <- err })
		return <-done
	},
}

// savedHousehold asks the book for its scope, so the variable cannot have it from the start.
func init() { unsent.Household = savedHousehold }

// appliedRecords is the last time changes of other devices were saved here. Everything up to cursor
// came from them or was sent to them.
var appliedRecords struct {
	app        *appstate.App
	generation string
	cursor     uint64
}

// keepUnsent adds a save to the unsent changes, in the same values as the household. kept is false for
// a household that belongs to no account yet. The caller calls release when the values are written, or
// when they could not be.
func keepUnsent(workspace, rawOwner string, values map[string]string, changes []store.RecordChange, whole bool) (release func(), kept bool) {
	scope, ok := unsent.Scope(workspace, rawOwner)
	if !ok || uistate.SampleActive() {
		return func() {}, false
	}
	return unsent.Add(scope, changes, whole, func(text string) { values[v2ScopeKey(v2UnsentKeyPrefix, scope)] = text }), true
}

func savedHousehold(scope conflictcheckpoint.Scope) ([]byte, error) {
	snapshot, err := readDurableDatasetSnapshot()
	if err != nil {
		return nil, err
	}
	if own, ok := unsent.Scope(snapshot.workspace, snapshot.Values[datasetOwnerKey]); !ok || !own.Same(scope) {
		return nil, errTabSuperseded
	}
	saved := snapshot.saved()
	saved.Open = openLegacyDataset
	whole, err := saved.Portable()
	return []byte(whole), err
}

// syncV2 runs one sync, with everything this device has saved.
func syncV2(ctx context.Context, eng *syncengine.Engine, scope conflictcheckpoint.Scope) error {
	if err := unsent.Move(eng, scope); err != nil {
		scheduleV2Retry(5 * time.Second)
		return err
	}
	if !tabSuperseded() {
		if err := eng.StageWholeCopyIfFirstSync(); err != nil {
			scheduleV2Retry(5 * time.Second)
			return err
		}
	}
	return eng.RequestSync(ctx)
}

// firstUnsent makes a choice between two copies with everything this device has saved.
func firstUnsent(eng *syncengine.Engine, choose func() error) error {
	scope, ok := currentV2Scope()
	if !ok {
		return syncengine.ErrIdentityUnknown
	}
	if err := unsent.Move(eng, scope); err != nil {
		return err
	}
	return choose()
}
