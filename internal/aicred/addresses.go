// SPDX-License-Identifier: MIT

package aicred

import (
	"strings"
	"sync"

	"github.com/monstercameron/CashFlux/internal/aiprovider"
)

// Addresses remembers for which address each key was entered, so that a key never goes to another
// service because the address in Settings changed: by typing, a backup or a sync. The zero value
// knows no key.
type Addresses struct {
	mu    sync.Mutex
	byKey map[string]string
}

// Entered says that a person entered or confirmed a key for an address. An address that cannot be
// used is not remembered.
func (a *Addresses) Entered(key, address string) {
	key = strings.TrimSpace(key)
	address, err := aiprovider.Address(address)
	if key == "" || err != nil {
		return
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.byKey == nil {
		a.byKey = make(map[string]string)
	}
	a.byKey[key] = address
}

// Of returns the address a key was entered for, or "" when that is not known.
func (a *Addresses) Of(key string) string {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.byKey[strings.TrimSpace(key)]
}

// Fits reports whether a key may go to an address.
func (a *Addresses) Fits(key, address string) bool {
	return strings.TrimSpace(key) == "" || aiprovider.SameService(a.Of(key), address)
}
