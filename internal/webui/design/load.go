// SPDX-License-Identifier: MIT

package design

import (
	"context"
	"sync/atomic"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/stopgap"
)

// Data is something a page reads from the kernel. It loads again after every commit and keeps
// showing what it has meanwhile.
type Data[T any] struct {
	raw *rawData
}

// loadKey is kept for askabout.go.
type loadKey[K comparable] struct {
	commits uint64
	key     K
}

// rawBox wraps a loaded answer behind a pointer so rx compares pointer identity (never panicking on
// uncomparable slices, maps, or structs) and WatchSync copies only a pointer into last.
type rawBox struct {
	value any
}

type rawKey struct {
	commits uint64
	key     any
}

// rawData is the non-generic core shared by every Read/ReadBy/Data[T] so GoWebFrameWerks/rx only
// monomorphizes Resource and Signal once for all page reads.
type rawData struct {
	resource *rx.Resource[*rawBox]
	// last is the newest value that loaded. The resource itself forgets it when loading
	// fails: monstercameron/GoWebFrameWerks#212.
	last   *rx.Signal[*rawBox]
	closed atomic.Bool
	// asked is the key of the last question, nil before the first.
	asked atomic.Pointer[any]
}

// painted waits until the browser has painted. It is a variable for the tests.
var painted = stopgap.Painted

// another notes what is asked, and reports whether that changed while an answer shows, which is what a tap
// or a typed letter does. The answer to a tap is what it changes on the page at once. Without a pause the
// question would be worked out before the browser can show that, as part of the tap.
func (r *rawData) another(key any) bool {
	before := r.asked.Swap(&key)
	return before != nil && *before != key && r.last.Peek() != nil
}

// After a read that took longRead the browser gets a turn before the answer is drawn, so that working it
// out and drawing it are two short pauses and not a long one. A quicker answer is drawn at once: the
// placeholder of a page must not flash up for what is already there.
const longRead = 30 * time.Millisecond

func newRawData(ctx context.Context, by func(*rx.Track) any, query func(context.Context, any) (any, error)) *rawData {
	rt := Use(ctx)
	commits := rt.refresh.version
	source := func(t *rx.Track) rawKey { return rawKey{commits.Get(t), by(t)} }
	r := &rawData{last: rx.New[*rawBox](nil)}
	r.resource = rx.NewResourceSource(ctx, source, func(ctx context.Context, k rawKey) (*rawBox, error) {
		if r.another(k.key) {
			if err := painted(ctx); err != nil {
				return nil, err
			}
		}
		long := time.NewTimer(longRead)
		defer long.Stop()
		value, err := query(ctx, k.key)
		if err != nil {
			return nil, err
		}
		select {
		case <-long.C:
			if err := giveTurn(ctx); err != nil {
				return nil, err
			}
		default:
		}
		return &rawBox{value: value}, nil
	})
	Loading(ctx, r.resource.IsLoading)
	rx.WatchSync(ctx, func(t *rx.Track) {
		if r.closed.Load() {
			return
		}
		if box, ok := r.resource.Data(t); ok && !r.closed.Load() {
			r.last.Set(box)
		}
	})
	// Drop retained page answers when the owning page is left (fixes /allocate and /recurring leak).
	rx.OnCleanup(ctx, func() {
		r.closed.Store(true)
		r.last.Set(nil)
		r.resource.Mutate(nil)
	})
	return r
}

// Loading makes ReadsPending know of something that loads without Read or ReadBy, until the part of ctx is gone.
func Loading(ctx context.Context, now rx.Getter[bool]) {
	reads := &Use(ctx).reads
	// An answer is there a moment before the page is drawn with it. What the page last saw changes with the drawing.
	var seen atomic.Bool
	rx.WatchSync(ctx, func(t *rx.Track) { seen.Store(now(t)) })
	reads.Store(&seen, func() bool { return seen.Load() || now(rx.Untracked()) })
	rx.OnCleanup(ctx, func() { reads.Delete(&seen) })
}

// ReadsPending reports whether anything on the page is loading, the first time or again, or is there and not drawn
// yet, or a command still holds back what will be read after it.
func (r *Runtime) ReadsPending() bool {
	pending := r.refresh.holds.Peek() > 0
	r.reads.Range(func(_, loading any) bool {
		now, _ := loading.(func() bool)
		pending = pending || now()
		return !pending
	})
	return pending
}

func (r *rawData) ready(t *rx.Track) bool { return r.last.Get(t) != nil }
func (r *rawData) reload()                { r.resource.Refetch() }
func (r *rawData) err(t *rx.Track) error  { return r.resource.Err(t) }

// reoffered loads what a control offers, and loads it again after every commit.
func reoffered[T any](ctx context.Context, query func(context.Context) (T, error)) *rx.Resource[T] {
	found := rx.NewResourceSource(ctx, Use(ctx).refresh.version.Get, func(ctx context.Context, _ uint64) (T, error) { return query(ctx) }, rx.WithKeepPrevious[T]())
	Loading(ctx, found.IsLoading)
	return found
}

// Read loads data with a query that takes no arguments.
func Read[T any](ctx context.Context, query func(context.Context) (T, error)) *Data[T] {
	return &Data[T]{raw: newRawData(ctx, func(*rx.Track) any { return struct{}{} }, func(ctx context.Context, _ any) (any, error) {
		return query(ctx)
	})}
}

// ReadNow is Read for the little that the first drawing already needs, such as the menu as somebody
// arranged it: drawn a moment later it would change before their eyes. It asks before it returns, so the
// query has to be quick. When that fails, the data comes as with Read.
func ReadNow[T any](ctx context.Context, query func(context.Context) (T, error)) *Data[T] {
	d := Read(ctx, query)
	if value, err := query(ctx); err == nil && d.raw.last.Peek() == nil {
		d.raw.last.Set(&rawBox{value: value})
	}
	return d
}

// ReadBy loads data with a query that depends on a value, such as the period or the open record.
// It loads again when the value changes.
func ReadBy[K comparable, T any](ctx context.Context, by rx.Getter[K], query func(context.Context, K) (T, error)) *Data[T] {
	return &Data[T]{raw: newRawData(ctx, func(t *rx.Track) any { return by(t) }, func(ctx context.Context, k any) (any, error) {
		return query(ctx, k.(K))
	})}
}

// alertsKey is the value a query of ReadAlertsBy depends on, with the state of the alerts.
type alertsKey struct {
	alerts uint64
	by     any
}

// ReadAlertsBy is ReadBy for what shows alerts. Other data is not read again for a commit that changed
// only alerts.
func ReadAlertsBy[K comparable, T any](ctx context.Context, by rx.Getter[K], query func(context.Context, K) (T, error)) *Data[T] {
	alerts := Use(ctx).refresh.alerts
	return &Data[T]{raw: newRawData(ctx, func(t *rx.Track) any { return alertsKey{alerts.Get(t), by(t)} }, func(ctx context.Context, k any) (any, error) {
		return query(ctx, k.(alertsKey).by.(K))
	})}
}

// Get returns the data, and whether there is any yet.
func (d *Data[T]) Get(t *rx.Track) (T, bool) {
	if last := d.raw.last.Get(t); last != nil {
		if last.value == nil {
			var zero T
			return zero, true
		}
		return last.value.(T), true
	}
	var zero T
	return zero, false
}

// Ready reports that there is data.
func (d *Data[T]) Ready(t *rx.Track) bool { return d.raw.ready(t) }

// Peek returns the data without following it, for use in event handlers.
func (d *Data[T]) Peek() T {
	value, _ := d.Get(rx.Untracked())
	return value
}

// Reload asks again, for a "Try again" button.
func (d *Data[T]) Reload() { d.raw.reload() }

// Err returns the error from the most recent load, or nil.
func (d *Data[T]) Err(t *rx.Track) error { return d.raw.err(t) }

// Field returns a getter for one part of the data; the zero value until it has loaded.
func Field[T, F any](d *Data[T], pick func(T) F) rx.Getter[F] {
	return func(t *rx.Track) F {
		if value, ok := d.Get(t); ok {
			return pick(value)
		}
		var zero F
		return zero
	}
}

// LoadOpts parameterises Load.
type LoadOpts[T any] struct {
	Data *Data[T]
	// Lines is how many placeholder lines stand in while loading. Give the usual height of the
	// content; 4 when unset.
	Lines int
	// Empty reports that there is nothing to show, and EmptyView says what will be here and how to
	// start. Leave both out when the content explains itself.
	Empty     func(T) bool
	EmptyView *widgets.EmptyOpts
	View      func(ctx context.Context, value rx.Getter[T]) h.Node
}

type loadState int

const (
	loading loadState = iota
	failed
	empty
	ready
)

// Load shows data, or why there is none. When loading again fails it keeps what it has and says so.
// Every part of a page that reads from the kernel goes through it, so one part can fail while the
// others keep working.
func Load[T any](ctx context.Context, o LoadOpts[T]) h.Node {
	l := loadView{
		ready: o.Data.Ready, err: o.Data.raw.err, again: o.Data.Reload, lines: o.Lines, none: o.EmptyView,
		view: func(ctx context.Context) h.Node {
			return o.View(ctx, func(t *rx.Track) T {
				value, _ := o.Data.Get(t)
				return value
			})
		},
	}
	if o.Empty != nil && o.EmptyView != nil {
		l.empty = func(t *rx.Track) bool {
			value, ok := o.Data.Get(t)
			return ok && o.Empty(value)
		}
	}
	return l.draw(ctx)
}

// loadView is a Load without the type of its data, so that it is compiled once.
type loadView struct {
	ready, empty rx.Getter[bool] // empty may be nil
	err          rx.Getter[error]
	again        func()
	lines        int
	none         *widgets.EmptyOpts
	view         func(context.Context) h.Node
}

func (l loadView) state(t *rx.Track) loadState {
	switch {
	case l.empty != nil && l.empty(t):
		return empty
	case l.ready(t):
		return ready
	case l.err(t) != nil:
		return failed
	}
	return loading
}

func (l loadView) draw(ctx context.Context) h.Node {
	hold, _ := ctx.Value(drawerHoldKey{}).(*drawerHold)
	problem := func(ctx context.Context) h.Node { return loadFailed(ctx, l.err(rx.Untracked()), l.again) }
	return h.Key(l.state, func(ctx context.Context, s loadState) h.Node {
		switch s {
		case failed:
			return problem(ctx)
		case empty:
			return EmptyState(ctx, *l.none)
		case ready:
			if hold != nil {
				rx.AfterCommit(ctx, hold.notifyLoaded)
			}
			return h.Fragment(h.If(func(t *rx.Track) bool { return l.err(t) != nil }, problem), l.view(ctx))
		}
		return widgets.Skeleton(ctx, widgets.SkeletonOpts{Lines: max(l.lines, 1)})
	})
}

// LoadFailed renders the app's standard inline error notice with a retry action for a read that
// failed outside Load (such as a deferred opening summary or side-column suggestions).
func LoadFailed(ctx context.Context, err error, retry func()) h.Node {
	return loadFailed(ctx, err, retry)
}

func loadFailed(ctx context.Context, err error, retry func()) h.Node {
	return Notice(ctx, widgets.AlertOpts{
		Tone: widgets.ToneDanger, Live: true, Title: kit.Msg("web.load.failed"), Text: kit.Lit(Use(ctx).Problem(err)),
		Actions: []widgets.Action{{ID: "retry", Label: kit.Msg("web.load.retry"), Variant: kit.Secondary, OnClick: retry}},
	})
}
