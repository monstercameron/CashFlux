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
	// alerts is version for the commits that changed only alerts.
	alerts *rx.Signal[uint64]
	holds  *rx.Signal[int]
}

// longestHold is for a command that goes on after its first commit, such as one that asks a service.
const longestHold = time.Second

// newRefresh follows commits, and alerts unless that is nil.
func newRefresh(ctx context.Context, commits, alerts *rx.Signal[uint64]) *refresh {
	if alerts == nil {
		alerts = rx.New(uint64(0))
	}
	r := &refresh{version: rx.New(commits.Peek()), alerts: rx.New(alerts.Peek()), holds: rx.New(0)}
	r.follow(ctx, commits, r.version)
	r.follow(ctx, alerts, r.alerts)
	return r
}

func (r *refresh) follow(ctx context.Context, commits, version *rx.Signal[uint64]) {
	rx.WatchSync(ctx, func(t *rx.Track) {
		now := commits.Get(t)
		switch {
		case r.holds.Get(t) == 0:
			version.Set(now)
		case version.Peek() != now:
			rx.After(ctx, longestHold, func() { version.Set(commits.Peek()) })
		}
	})
}

// hold keeps what is loaded until release is called. Calling that again does nothing.
func (r *refresh) hold() (release func()) {
	r.holds.Update(func(n int) int { return n + 1 })
	var once sync.Once
	return func() { once.Do(func() { r.holds.Update(func(n int) int { return n - 1 }) }) }
}
