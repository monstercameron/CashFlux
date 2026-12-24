// SPDX-License-Identifier: MIT

//go:build js && wasm

package uistate

import (
	"sync"
	"syscall/js"
)

// RenderQueue schedules background state writes onto browser macrotasks so a
// goroutine never triggers a component render directly (which panics under the
// hook threading guard when another render pass owns the active fiber). Calling
// Close cancels every pending write when an effect cleans up or is superseded.
type RenderQueue struct {
	mu     sync.Mutex
	closed bool
	nextID uint64
	stops  map[uint64]func()
}

// Post schedules fn on a zero-delay browser timer unless the queue is closed.
func (q *RenderQueue) Post(fn func()) {
	q.mu.Lock()
	if q.closed {
		q.mu.Unlock()
		return
	}
	id := q.nextID
	q.nextID++
	if q.stops == nil {
		q.stops = map[uint64]func(){}
	}
	fired := false
	q.mu.Unlock()
	stop := postMacrotask(func() {
		q.mu.Lock()
		fired = true
		closed := q.closed
		delete(q.stops, id)
		q.mu.Unlock()
		if !closed {
			fn()
		}
	})
	q.mu.Lock()
	if q.closed {
		q.mu.Unlock()
		stop()
		return
	}
	if !fired {
		q.stops[id] = stop
	}
	q.mu.Unlock()
}

// Close marks the queue closed and cancels every pending timer.
func (q *RenderQueue) Close() {
	q.mu.Lock()
	q.closed = true
	stops := q.stops
	q.stops = nil
	q.mu.Unlock()
	for _, stop := range stops {
		stop()
	}
}

func postMacrotask(fn func()) func() {
	active := true
	var cb js.Func
	cb = js.FuncOf(func(js.Value, []js.Value) any {
		if active {
			active = false
			fn()
		}
		cb.Release()
		return nil
	})
	timer := js.Global().Call("setTimeout", cb, 0)
	return func() {
		if !active {
			return
		}
		active = false
		js.Global().Call("clearTimeout", timer)
		cb.Release()
	}
}
