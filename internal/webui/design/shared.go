// SPDX-License-Identifier: MIT

package design

import (
	"context"
	"slices"
	"sync"

	"github.com/monstercameron/GoWebFrameWerks/rx"
)

// Shared is a value that a part of a page has for a place outside of it, such as the answer of a tab for the head
// of its page. When a part is drawn anew, the old and the new one are there together for a moment, and either can
// speak last. The one that was drawn last counts, and one that goes takes only its own value along.
type Shared[T comparable] struct {
	mu   sync.Mutex
	said []*voice[T]
	now  *rx.Signal[T]
}

type voice[T comparable] struct{ value T }

// NewShared returns a Shared without a value.
func NewShared[T comparable]() *Shared[T] {
	var none T
	return &Shared[T]{now: rx.New(none)}
}

// Get returns the value, and the zero value while no part has one.
func (s *Shared[T]) Get(t *rx.Track) T { return s.now.Get(t) }

// Peek is Get for an event handler.
func (s *Shared[T]) Peek() T { return s.now.Peek() }

// From returns how the part that is drawn in ctx says its value. The zero value is none.
func (s *Shared[T]) From(ctx context.Context) func(T) {
	mine := &voice[T]{}
	s.mu.Lock()
	s.said = append(s.said, mine)
	s.mu.Unlock()
	rx.OnCleanup(ctx, func() {
		s.mu.Lock()
		s.said = slices.DeleteFunc(s.said, func(v *voice[T]) bool { return v == mine })
		s.mu.Unlock()
		s.tell()
	})
	return func(value T) {
		s.mu.Lock()
		mine.value = value
		s.mu.Unlock()
		s.tell()
	}
}

// tell shows the value of the part that was drawn last and has one.
func (s *Shared[T]) tell() {
	var none, last T
	s.mu.Lock()
	for _, v := range s.said {
		if v.value != none {
			last = v.value
		}
	}
	s.mu.Unlock()
	s.now.Set(last)
}
