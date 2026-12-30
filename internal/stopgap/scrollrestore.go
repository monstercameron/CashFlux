// SPDX-License-Identifier: MIT

package stopgap

import (
	"context"
	"maps"
	"math"
	"slices"
	"sync"
	"time"
)

const (
	// maxRestoreDuration bounds how long a clamped Back scroll waits after the page stops filling.
	maxRestoreDuration = time.Second
	// maxLoadingDuration bounds how long a clamped Back scroll waits while the page is still
	// loading data or mounting progressive rows.
	maxLoadingDuration = 30 * time.Second
	// placedDuration is how long the place is kept once it is found. The router moves the focus to the title
	// of the page about then, and the browser scrolls up to it.
	placedDuration = 300 * time.Millisecond
)

// scrollRestorer coordinates clamped Back scroll replay with at most one layout check per
// animation frame, waiting while the page is still loading or mounting rows, using wall-clock
// timeouts (so 60 Hz and 120 Hz+ screens behave identically), immediate cancellation on user
// input/scroll or route change, and zero work when nothing is pending.
type scrollRestorer struct {
	now           func() time.Time
	currentKey    func() string
	readMaxY      func() (float64, bool)
	readY         func() float64
	isFilling     func() bool
	hurry         func() // draws at once what still waits for its turn, or nil
	applyScroll   func(x, y float64)
	scheduleFrame func(func())
	cancelFrame   func()

	mu             sync.Mutex
	active         bool
	key            string
	x, y           float64
	started        time.Time
	readyAt        time.Time
	placedAt       time.Time // zero until the place is found
	frameScheduled bool
	inSelfScroll   bool
}

func (r *scrollRestorer) filling() bool {
	return r.isFilling != nil && r.isFilling()
}

// stillFilling is filling after what waits for its turn was drawn. What is still being read stays.
func (r *scrollRestorer) stillFilling() bool {
	if !r.filling() {
		return false
	}
	if r.hurry != nil {
		r.hurry()
	}
	return r.filling()
}

// returns are the parts of the page that draw themselves later, see OnReturn.
var returns struct {
	mu    sync.Mutex
	last  int
	parts map[int]func()
}

// OnReturn calls draw, until ctx ends, when somebody goes back to a place further down and the page is not
// drawn that far. A list whose rows would come one by one draws all of them, in the frame in which the
// place is found: otherwise the page stands at its top until then and jumps.
func OnReturn(ctx context.Context, draw func()) {
	returns.mu.Lock()
	defer returns.mu.Unlock()
	if returns.parts == nil {
		returns.parts = map[int]func(){}
	}
	returns.last++
	id := returns.last
	returns.parts[id] = draw
	context.AfterFunc(ctx, func() {
		returns.mu.Lock()
		defer returns.mu.Unlock()
		delete(returns.parts, id)
	})
}

func drawForReturn() {
	returns.mu.Lock()
	parts := slices.Collect(maps.Values(returns.parts))
	returns.mu.Unlock()
	for _, draw := range parts {
		draw()
	}
}

func (r *scrollRestorer) onScrollTo(x, y float64) bool {
	if y <= 0 {
		r.cancel()
		return false
	}
	filling := r.filling()
	maxY, ok := r.readMaxY()
	if !ok || (!filling && maxY+4 >= y) {
		r.cancel()
		return false
	}
	key := r.currentKey()
	started := r.now()
	var readyAt time.Time
	if !filling {
		readyAt = started
	}

	r.mu.Lock()
	r.active = true
	r.key = key
	r.x = x
	r.y = y
	r.started = started
	r.readyAt = readyAt
	r.placedAt = time.Time{}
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
	started, placedAt := r.started, r.placedAt
	r.mu.Unlock()

	now := r.now()
	if r.currentKey() != key || now.Sub(started) >= maxLoadingDuration {
		r.cancel()
		return
	}
	if !placedAt.IsZero() {
		r.keepPlace(x, y, now.Sub(placedAt))
		return
	}

	if r.stillFilling() {
		r.mu.Lock()
		if !r.active {
			r.mu.Unlock()
			return
		}
		r.readyAt = time.Time{}
		r.mu.Unlock()
		r.requestCheck()
		return
	}

	r.mu.Lock()
	if !r.active {
		r.mu.Unlock()
		return
	}
	if r.readyAt.IsZero() {
		r.readyAt = now
	}
	readyAt := r.readyAt
	r.mu.Unlock()

	maxY, ok := r.readMaxY()
	if ok && maxY+4 < y && r.hurry != nil {
		// What waits for its turn without holding room for itself, such as a part of a design.Stage.
		r.hurry()
		maxY, ok = r.readMaxY()
	}
	if ok && maxY+4 >= y && !r.filling() {
		r.mu.Lock()
		r.placedAt = now
		r.mu.Unlock()
		r.scroll(x, y)
		r.requestCheck()
		return
	}

	if now.Sub(readyAt) >= maxRestoreDuration {
		r.cancel()
		return
	}
	r.requestCheck()
}

// keepPlace goes there again when something other than the person scrolled up from it.
func (r *scrollRestorer) keepPlace(x, y float64, since time.Duration) {
	if since >= placedDuration {
		r.cancel()
		return
	}
	if r.readY() <= 0 {
		r.scroll(x, y)
	}
	r.requestCheck()
}

func (r *scrollRestorer) scroll(x, y float64) {
	r.mu.Lock()
	r.inSelfScroll = true
	r.mu.Unlock()
	r.applyScroll(x, y)
	r.mu.Lock()
	r.inSelfScroll = false
	r.mu.Unlock()
}

// onScrolled is told of every scrolling, and where it led. To the top and to the place itself go the browser
// and the restorer; everywhere else it was the person.
func (r *scrollRestorer) onScrolled(y float64) {
	r.mu.Lock()
	own := y <= 0 || math.Abs(y-r.y) <= 4
	r.mu.Unlock()
	if !own {
		r.onUserScroll()
	}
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
