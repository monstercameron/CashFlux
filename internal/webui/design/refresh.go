// SPDX-License-Identifier: MIT

package design

import (
	"context"
	"sync"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/rx"
)

// refresh says when loaded data is read again. It follows the commits, but waits while a command
// still has something to do. A record that is deleted is left first and then read again: the other
// way round its drawer would say that somebody else removed it.
type refresh struct {
	version *rx.Signal[uint64]
	holds   *rx.Signal[int]
}

// longestHold is for a command that goes on after its first commit, such as one that asks a service.
const longestHold = time.Second

func newRefresh(ctx context.Context, commits *rx.Signal[uint64]) *refresh {
	r := &refresh{version: rx.New(commits.Peek()), holds: rx.New(0)}
	rx.WatchSync(ctx, func(t *rx.Track) {
		now := commits.Get(t)
		switch {
		case r.holds.Get(t) == 0:
			r.version.Set(now)
		case r.version.Peek() != now:
			rx.After(ctx, longestHold, func() { r.version.Set(commits.Peek()) })
		}
	})
	return r
}

// hold keeps what is loaded until release is called. Calling that again does nothing.
func (r *refresh) hold() (release func()) {
	r.holds.Update(func(n int) int { return n + 1 })
	var once sync.Once
	return func() { once.Do(func() { r.holds.Update(func(n int) int { return n - 1 }) }) }
}
