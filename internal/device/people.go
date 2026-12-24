// SPDX-License-Identifier: MIT

package device

import (
	"encoding/json"
	"errors"
	"fmt"

	kh "github.com/monstercameron/CashFlux/internal/kernel/household"
)

// The names under which who is using the app and the PINs are kept, matching the current app.
const (
	activeIdentityKey = "cashflux:active-identity"
	memberPINsKey     = "cashflux:member-pins"
)

// NewPeople returns the household.Device backed by drawer. Without a drawer it keeps choices and
// PINs in memory until the app ends.
func NewPeople(drawer Drawer) kh.Device {
	if drawer == nil {
		return new(kh.Memory)
	}
	return &people{drawer: drawer}
}

type people struct {
	drawer Drawer
}

var _ kh.Device = (*people)(nil)

// Chosen implements household.Device.
func (p *people) Chosen() (string, error) { return p.drawer.Get(activeIdentityKey) }

// Choose implements household.Device.
func (p *people) Choose(personID string) error {
	if _, err := p.drawer.Get(activeIdentityKey); err != nil {
		return err
	}
	return p.drawer.Set(map[string]string{activeIdentityKey: personID})
}

// PINs implements household.Device.
func (p *people) PINs() (map[string]kh.PIN, error) {
	pins := map[string]kh.PIN{}
	raw, err := p.drawer.Get(memberPINsKey)
	if err != nil || raw == "" {
		return pins, err
	}
	if err := json.Unmarshal([]byte(raw), &pins); err != nil {
		return nil, fmt.Errorf("device: the saved PINs are damaged: %w", err)
	}
	if pins == nil {
		return nil, errors.New("device: the saved PINs are damaged")
	}
	return pins, nil
}

// KeepPINs implements household.Device.
func (p *people) KeepPINs(pins map[string]kh.PIN) error {
	value := ""
	if len(pins) > 0 {
		raw, err := json.Marshal(pins)
		if err != nil {
			return fmt.Errorf("device: keep PINs: %w", err)
		}
		value = string(raw)
	}
	return p.drawer.Set(map[string]string{memberPINsKey: value})
}
