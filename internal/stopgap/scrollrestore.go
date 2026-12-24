// SPDX-License-Identifier: MIT

package stopgap

import (
	"sync"
	"time"
)

const (
	// maxRestoreDuration bounds how long a clamped Back scroll waits for content to grow.
	maxRestoreDuration = time.Second
	// maxRestoreLooks caps total layout checks even on high-refresh displays.
	maxRestoreLooks = 60
)

// scrollRestorer coordinates clamped Back scroll replay with at most one layout check per
// animation frame, a short timeout, immediate cancellation on user input/scroll or route change,
// and zero work when nothing is pending.
type scrollRestorer struct {
	now           func() time.Time
	currentKey    func() string
	readMaxY      func() (float64, bool)
	applyScroll   func(x, y float64)
	scheduleFrame func(func())
	cancelFrame   func()

	mu             sync.Mutex
	active         bool
	key            string
	x, y           float64
	started        time.Time
	looks          int
	frameScheduled bool
	inSelfScroll   bool
}

func (r *scrollRestorer) onScrollTo(x, y float64) bool {
	if y <= 0 {
		r.cancel()
		return false
	}
	maxY, ok := r.readMaxY()
	if !ok || maxY+4 >= y {
		r.cancel()
		return false
	}
	key := r.currentKey()
	started := r.now()

	r.mu.Lock()
	r.active = true
	r.key = key
	r.x = x
	r.y = y
	r.started = started
	r.looks = 0
	needSchedule := !r.frameScheduled
	if needSchedule {
		r.frameScheduled = true
	}
	r.mu.Unlock()

	if needSchedule {
		r.scheduleFrame(r.onFrame)
	}
	return true
}

func (r *scrollRestorer) trackRoute() {
	r.mu.Lock()
	active := r.active
	key := r.key
	r.mu.Unlock()
	if !active {
		return
	}
	if r.currentKey() != key {
		r.cancel()
	}
}

func (r *scrollRestorer) requestCheck() {
	r.mu.Lock()
	if !r.active || r.frameScheduled {
		r.mu.Unlock()
		return
	}
	r.frameScheduled = true
	r.mu.Unlock()
	r.scheduleFrame(r.onFrame)
}

func (r *scrollRestorer) onFrame() {
	r.mu.Lock()
	r.frameScheduled = false
	if !r.active {
		r.mu.Unlock()
		return
	}
	key, x, y := r.key, r.x, r.y
	started, looks := r.started, r.looks
	r.mu.Unlock()

	if r.currentKey() != key || r.now().Sub(started) >= maxRestoreDuration || looks >= maxRestoreLooks {
		r.cancel()
		return
	}

	r.mu.Lock()
	if !r.active {
		r.mu.Unlock()
		return
	}
	r.looks++
	looks = r.looks
	r.mu.Unlock()

	maxY, ok := r.readMaxY()
	if ok && maxY+4 >= y {
		r.cancel()
		r.mu.Lock()
		r.inSelfScroll = true
		r.mu.Unlock()
		r.applyScroll(x, y)
		r.mu.Lock()
		r.inSelfScroll = false
		r.mu.Unlock()
		return
	}

	if looks >= maxRestoreLooks || r.now().Sub(started) >= maxRestoreDuration {
		r.cancel()
		return
	}
	r.requestCheck()
}

func (r *scrollRestorer) onUserScroll() {
	r.mu.Lock()
	if r.inSelfScroll || !r.active {
		r.mu.Unlock()
		return
	}
	r.mu.Unlock()
	r.cancel()
}

func (r *scrollRestorer) cancel() {
	r.mu.Lock()
	r.active = false
	hadFrame := r.frameScheduled
	r.frameScheduled = false
	r.mu.Unlock()
	if hadFrame && r.cancelFrame != nil {
		r.cancelFrame()
	}
}
