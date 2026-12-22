// SPDX-License-Identifier: MIT

package household

import (
	"maps"
	"sync"
)

// Memory is a Device that remembers until the app ends, for tests and for hosts that have nowhere to
// keep PINs. The zero value is ready to use.
type Memory struct {
	mu     sync.Mutex
	chosen string
	pins   map[string]PIN
}

var _ Device = (*Memory)(nil)

// Chosen implements Device.
func (m *Memory) Chosen() (string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.chosen, nil
}

// Choose implements Device.
func (m *Memory) Choose(personID string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.chosen = personID
	return nil
}

// PINs implements Device.
func (m *Memory) PINs() (map[string]PIN, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := maps.Clone(m.pins)
	if out == nil {
		out = map[string]PIN{}
	}
	return out, nil
}

// KeepPINs implements Device.
func (m *Memory) KeepPINs(pins map[string]PIN) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.pins = maps.Clone(pins)
	return nil
}
