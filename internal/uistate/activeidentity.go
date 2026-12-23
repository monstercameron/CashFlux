// SPDX-License-Identifier: MIT

//go:build js && wasm

package uistate

import (
	"encoding/json"
	"errors"
	"fmt"

	"github.com/monstercameron/CashFlux/internal/appstate"
	"github.com/monstercameron/CashFlux/internal/browserstore"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/apphost"
	"github.com/monstercameron/CashFlux/internal/kernel/household"
	"github.com/monstercameron/CashFlux/internal/memberrole"
	"github.com/monstercameron/CashFlux/internal/store"
)

// Both are kept in the browser and not in the dataset: they say something about this device, and the
// dataset goes to others.
const (
	activeIdentityStore = "cashflux:active-identity"
	memberPINsStore     = "cashflux:member-pins"
)

// memberDevice keeps who is using the app, and the PINs, in the browser's protected storage.
type memberDevice struct{}

var _ household.Device = memberDevice{}

// Chosen implements household.Device.
func (memberDevice) Chosen() (string, error) { return protected(activeIdentityStore) }

// Choose implements household.Device.
func (memberDevice) Choose(personID string) error {
	if _, err := protected(activeIdentityStore); err != nil {
		return err
	}
	browserstore.Set(activeIdentityStore, personID)
	return nil
}

// PINs implements household.Device.
func (memberDevice) PINs() (map[string]household.PIN, error) {
	pins := map[string]household.PIN{}
	raw, err := protected(memberPINsStore)
	if err != nil || raw == "" {
		return pins, err
	}
	if err := json.Unmarshal([]byte(raw), &pins); err != nil {
		return nil, fmt.Errorf("uistate: the saved PINs are damaged: %w", err)
	}
	if pins == nil {
		return nil, errors.New("uistate: the saved PINs are damaged")
	}
	return pins, nil
}

// KeepPINs implements household.Device.
func (memberDevice) KeepPINs(pins map[string]household.PIN) error {
	raw, err := json.Marshal(pins)
	if err != nil {
		return fmt.Errorf("uistate: keep PINs: %w", err)
	}
	browserstore.Set(memberPINsStore, string(raw))
	return nil
}

// protected reads a value, which the browser store refuses with a panic while it is locked or when the
// value cannot be opened.
func protected(key string) (value string, err error) {
	defer func() {
		if failure := recover(); failure != nil {
			var record *browserstore.RecordError
			if cause, ok := failure.(error); !ok || !errors.As(cause, &record) {
				panic(failure)
			}
			err = record
		}
	}()
	return browserstore.GetString(key), nil
}

// Actor returns who is using the app on this device and what they may do.
func Actor() kernel.Actor { return apphost.Acting(appstate.Default, memberDevice{}) }

// RoleIn returns what the person using the app on this device may do in the household with these members.
func RoleIn(members []domain.Member) domain.MemberRole {
	pins, err := memberDevice{}.PINs()
	if err != nil {
		return domain.RoleViewer
	}
	chosen, err := memberDevice{}.Chosen()
	if err != nil {
		return domain.RoleViewer
	}
	_, role := memberrole.Acting(members, chosen, func(id string) bool { _, ok := pins[id]; return ok })
	return role
}

// ActiveIdentityID returns the id of the person using the app, or "" when nobody was chosen.
func ActiveIdentityID() string { return Actor().MemberID }

// CanEdit reports whether the person using the app on this device may change the open household.
func CanEdit() bool { return appstate.Default != nil && appstate.Default.CanEdit() }

// MayReplace returns why the person using the app may not put the household after in the place of
// before, if so. It goes by what they may do in that household, which need not be the open one.
// When either cannot be read, that is not a reason.
func MayReplace(before, after []byte) error {
	here, err := store.Import(before)
	if err != nil {
		return nil
	}
	next, err := store.Import(after)
	if err != nil {
		return nil
	}
	role := RoleIn(here.Members)
	switch {
	case !memberrole.CanEditEntities(role):
		return appstate.ErrReadOnly
	case !memberrole.MayReplace(role, here.Members, next.Members):
		return appstate.ErrMembersChange
	}
	return nil
}

// MayReplay returns why the person using the app may not undo or redo these changes, if so.
func MayReplay(app *appstate.App, changes []store.RecordChange) error {
	if app == nil {
		return nil
	}
	return app.MayReplay(changes)
}
