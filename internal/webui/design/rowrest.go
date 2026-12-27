// SPDX-License-Identifier: MIT

package design

import (
	"sync"
	"time"
)

const (
	// restTime is how long rows that nobody looks at wait after a tap or a key. What a tap opens is drawn
	// within that time, also on a slow phone.
	restTime = time.Second
	// longestRest is how long they wait at most while somebody goes on typing or tapping.
	longestRest = 5 * time.Second
)

// restAfterTouch says how long to leave the browser to somebody who taps or types.
type restAfterTouch struct {
	mu          sync.Mutex
	first, last time.Time // of the touches that something waits for; zero without any
}

func (r *restAfterTouch) touch() {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.last = time.Now()
	if r.first.IsZero() {
		r.first = r.last
	}
}

// left is how much longer to wait, or 0.
func (r *restAfterTouch) left() time.Duration {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.first.IsZero() {
		return 0
	}
	end := r.last.Add(restTime)
	if latest := r.first.Add(longestRest); latest.Before(end) {
		end = latest
	}
	return max(0, time.Until(end))
}

// rested says that a few rows were drawn. While somebody still types or taps, the next ones wait again.
func (r *restAfterTouch) rested() {
	r.mu.Lock()
	defer r.mu.Unlock()
	if now := time.Now(); now.Before(r.last.Add(restTime)) {
		r.first = now
		return
	}
	r.first, r.last = time.Time{}, time.Time{}
}
