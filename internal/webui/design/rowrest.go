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

// restAfterTouch leaves the browser to somebody who taps or types.
type restAfterTouch struct {
	// resume goes on once nobody touches anything any more, and slice does a little in between for somebody
	// who never stops.
	resume, slice func()

	mu            sync.Mutex
	gen           uint64
	quiet, latest *time.Timer // both run while something rests, and are nil otherwise
}

// touch begins to rest, or goes on with it.
func (r *restAfterTouch) touch() {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.quiet != nil {
		r.quiet.Reset(restTime)
		return
	}
	r.gen++
	gen := r.gen
	r.quiet = time.AfterFunc(restTime, func() { r.end(gen) })
	r.latest = time.AfterFunc(longestRest, func() { r.between(gen) })
}

// resting reports whether to wait.
func (r *restAfterTouch) resting() bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.quiet != nil
}

// stop cancels any pending rest timers.
func (r *restAfterTouch) stop() {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.gen++
	if r.quiet != nil {
		r.quiet.Stop()
		r.quiet = nil
	}
	if r.latest != nil {
		r.latest.Stop()
		r.latest = nil
	}
}

func (r *restAfterTouch) end(gen uint64) {
	r.mu.Lock()
	if r.gen != gen || r.quiet == nil {
		r.mu.Unlock()
		return
	}
	if r.latest != nil {
		r.latest.Stop()
	}
	r.quiet, r.latest = nil, nil
	r.mu.Unlock()
	r.resume()
}

func (r *restAfterTouch) between(gen uint64) {
	r.mu.Lock()
	resting := r.gen == gen && r.quiet != nil
	if resting && r.latest != nil {
		r.latest.Reset(longestRest)
	}
	r.mu.Unlock()
	if resting {
		r.slice()
	}
}
