// SPDX-License-Identifier: MIT

package design

import "sync"

// guarded is a value that event handlers write and effects read. The browser has one thread, but a
// native build runs effects in the goroutine that publishes loaded data. No lock is held outside its
// methods, so it is safe to move the focus or to set a signal between two of them.
type guarded[T any] struct {
	mu    sync.Mutex
	value T
}

func (g *guarded[T]) get() T {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.value
}

func (g *guarded[T]) set(value T) { g.swap(value) }

// swap puts value in and returns the one that was there.
func (g *guarded[T]) swap(value T) T {
	g.mu.Lock()
	defer g.mu.Unlock()
	before := g.value
	g.value = value
	return before
}
