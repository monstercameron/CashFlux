// SPDX-License-Identifier: MIT

package design

import (
	"context"
	"sync"
	"sync/atomic"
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
	// day is the household's day on which everything was read. It only changes together with version.
	day   *rx.Signal[time.Time]
	today func() time.Time
	// read is that day as a number, so that only one of several who notice a new day reads again for it.
	read atomic.Int64
	ctx  context.Context
}

// longestHold is for a command that goes on after its first commit, such as one that asks a service.
const longestHold = time.Second

// newRefresh follows the commits of a Runtime, its alerts and the days.
func newRefresh(ctx context.Context, rt *Runtime) *refresh {
	some := func(s *rx.Signal[uint64]) *rx.Signal[uint64] {
		if s == nil {
			return rx.New(uint64(0))
		}
		return s
	}
	r := &refresh{version: rx.New(uint64(0)), alerts: rx.New(uint64(0)), holds: rx.New(0), ctx: ctx, today: func() time.Time { return time.Time{} }}
	if rt.Kernel != nil {
		r.today = rt.Kernel.Today
	}
	r.day = rx.New(r.today())
	r.read.Store(r.day.Peek().Unix())
	r.follow(ctx, rt.Commits, func() { r.again(true) })
	r.follow(ctx, some(rt.Alerts), func() {
		r.alerts.Update(func(n uint64) uint64 { return n + 1 })
		r.again(false)
	})
	r.follow(ctx, some(rt.Days), func() { r.again(false) })
	return r
}

// again reads everything again when the data changed or a new day has begun. A commit can be the first to
// notice that, and the clock then has nothing left to do.
func (r *refresh) again(changed bool) {
	day := r.today()
	if fresh := r.read.Swap(day.Unix()) != day.Unix(); !fresh && !changed {
		return
	}
	rx.Batch(r.ctx, func() {
		r.day.Set(day)
		r.version.Update(func(n uint64) uint64 { return n + 1 })
	})
}

// follow calls do after a signal has changed, once no command holds the data back any more.
func (r *refresh) follow(ctx context.Context, signal *rx.Signal[uint64], do func()) {
	var seen atomic.Uint64
	seen.Store(signal.Peek())
	catchUp := func() {
		if now := signal.Peek(); seen.Swap(now) != now {
			do()
		}
	}
	rx.WatchSync(ctx, func(t *rx.Track) {
		now := signal.Get(t)
		switch {
		case r.holds.Get(t) == 0:
			catchUp()
		case seen.Load() != now:
			rx.After(ctx, longestHold, catchUp)
		}
	})
}

// hold keeps what is loaded until release is called. Calling that again does nothing.
func (r *refresh) hold() (release func()) {
	r.holds.Update(func(n int) int { return n + 1 })
	var once sync.Once
	return func() { once.Do(func() { r.holds.Update(func(n int) int { return n - 1 }) }) }
}
