// SPDX-License-Identifier: MIT

package syncstate

import (
	"sync"
	"time"

	"github.com/monstercameron/CashFlux/internal/backoff"
)

// refusedInARow is how many renewed sign-ins the server may refuse before the person is told.
const refusedInARow = 3

// pauseSpread is the part of a pause that chance adds or takes away at most.
const pauseSpread = 0.3

// WatchPace says when to ask a server again for its stream of changes. A renewed sign-in starts the
// stream anew, so the pace belongs to the stream and not to one run of it. The zero value asks at once.
type WatchPace struct {
	mu sync.Mutex
	// failed counts the tries in a row that count for the pause, and refused the refusals in a row.
	failed, refused int
}

// Pause is how long to wait before the next try. chance, from 0 up to 1, moves it by up to
// pauseSpread, so that many devices do not come back in the same moment.
func (p *WatchPace) Pause(base, longest time.Duration, chance float64) time.Duration {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.failed == 0 {
		return 0
	}
	return backoff.Jitter(backoff.Delay(p.failed-1, base, longest), pauseSpread, chance)
}

// Failed notes that the stream ended or did not open.
func (p *WatchPace) Failed() {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.failed++
}

// Refused notes that the server refused the sign-in, before it is renewed: renewing starts the stream
// anew. The first time leaves the pause as it is, so that the renewed sign-in is tried at once. It is
// true when the person has to sign in again, and only once until the stream works.
func (p *WatchPace) Refused() (signInAgain bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.refused++
	if p.refused > 1 {
		p.failed++
	}
	return p.refused == refusedInARow+1
}

// NotRenewed notes that the sign-in could not be renewed after all, so that the last refusal says
// nothing about a renewed one.
func (p *WatchPace) NotRenewed() {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.refused == 1 {
		p.failed++ // it left the pause as it was
	}
	p.refused = max(p.refused-1, 0)
}

// SignInAgain is whether the person has been told to sign in again.
func (p *WatchPace) SignInAgain() bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.refused > refusedInARow
}

// Works notes that the stream proved to work, and is true when the person had been told otherwise.
func (p *WatchPace) Works() (after bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	after = p.refused > refusedInARow
	p.failed, p.refused = 0, 0
	return after
}

// Hurry leaves out the pause, because somebody came back to the page or the device is online again.
func (p *WatchPace) Hurry() {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.failed = 0
}
