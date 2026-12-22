// SPDX-License-Identifier: MIT

package design

import (
	"context"
	"sync"

	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/kit"

	"github.com/monstercameron/CashFlux/internal/kernel"
)

// SavedOpts parameterises NewSaved.
type SavedOpts[T comparable] struct {
	// Value is what is saved, usually a Field of the page's data.
	Value rx.Getter[T]
	Save  func(context.Context, T) (kernel.Receipt, error)
	// Done is the message with Undo. Leave it out where there is nothing to undo: the control itself
	// shows the change.
	Done kit.Text
}

// Saved ties a control to one saved value. The control follows the value and saves each change at
// once. When that fails it goes back to what is saved, and a message says why.
type Saved[T comparable] struct {
	SavedOpts[T]
	shown *rx.Signal[T]
	run   *Command

	mu      sync.Mutex
	wanted  T
	waiting int // changes that are not saved yet
}

// NewSaved returns a Saved for one control of the part of the page at ctx.
func NewSaved[T comparable](ctx context.Context, o SavedOpts[T]) *Saved[T] {
	s := &Saved[T]{SavedOpts: o, shown: rx.New(o.Value(rx.Untracked())), run: NewCommand(ctx)}
	rx.WatchSync(ctx, func(t *rx.Track) {
		value := o.Value(t)
		if s.left() == 0 {
			s.shown.Set(value)
		}
	})
	return s
}

// Signal is the value for the control to show.
func (s *Saved[T]) Signal() *rx.Signal[T] { return s.shown }

// IsBusy reports that a change is being saved.
func (s *Saved[T]) IsBusy(t *rx.Track) bool { return s.run.IsBusy(t) }

// Change saves another value. Use it as the control's OnChange. Of several changes in a row only the
// last one matters, so those that still wait are not saved on their own.
func (s *Saved[T]) Change(want T) {
	s.mu.Lock()
	s.wanted = want
	s.waiting++
	s.mu.Unlock()
	s.shown.Set(want)
	s.run.Queue(RunOpts{Done: s.Done, Do: s.save})
}

func (s *Saved[T]) save(ctx context.Context) (kernel.Receipt, error) {
	s.mu.Lock()
	want, later := s.wanted, s.waiting > 1
	s.mu.Unlock()
	saved := s.Value(rx.Untracked())
	if later || want == saved {
		if s.finish() == 0 {
			s.shown.Set(saved)
		}
		return kernel.Receipt{}, nil
	}
	receipt, err := s.Save(ctx, want)
	switch left := s.finish(); {
	case err != nil && left == 0:
		s.shown.Set(s.Value(rx.Untracked()))
	case err == nil && !receipt.Changed():
		// What is kept outside the records makes no commit, so the page is told to read it again.
		s.run.runtime.Commits.Update(func(n uint64) uint64 { return n + 1 })
	}
	return receipt, err
}

func (s *Saved[T]) left() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.waiting
}

func (s *Saved[T]) finish() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.waiting--
	return s.waiting
}
