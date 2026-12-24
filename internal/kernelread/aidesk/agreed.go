// SPDX-License-Identifier: MIT

package aidesk

import (
	"sync"
	"time"

	"github.com/monstercameron/CashFlux/internal/kernel"
)

// agreedFor is how long an agreement can be used.
const agreedFor = time.Hour

// Agreements are what offers named and nobody has sent yet. They are kept on this device, and only while
// the app runs. The zero value is ready to use.
type Agreements struct {
	mu   sync.Mutex
	open map[string]agreement
}

type agreement struct {
	what  string
	until time.Time
}

// Offer notes what would be sent, and returns the id that a person's yes comes back with. What names
// everything that must not change until then: the texts, the file and the service that gets them.
func (a *Agreements) Offer(what string, now time.Time) string {
	a.mu.Lock()
	defer a.mu.Unlock()
	for id, old := range a.open {
		if now.After(old.until) {
			delete(a.open, id)
		}
	}
	if a.open == nil {
		a.open = map[string]agreement{}
	}
	id := kernel.NewID()
	a.open[id] = agreement{what: what, until: now.Add(agreedFor)}
	return id
}

// Use returns what was agreed to with this id and forgets it, so that nothing is sent twice. The caller
// compares it with what it is about to send.
func (a *Agreements) Use(id string, now time.Time) (what string, ok bool) {
	a.mu.Lock()
	defer a.mu.Unlock()
	found, ok := a.open[id]
	delete(a.open, id)
	return found.what, ok && !now.After(found.until)
}
