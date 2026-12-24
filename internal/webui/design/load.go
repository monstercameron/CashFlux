// SPDX-License-Identifier: MIT

package design

import (
	"context"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"
)

// Data is something a page reads from the kernel. It loads again after every commit and keeps
// showing what it has meanwhile.
type Data[T any] struct {
	resource *rx.Resource[T]
	// last is the newest value that loaded. The resource itself forgets it when loading
	// fails: monstercameron/GoWebFrameWerks#212.
	last *rx.Signal[*T]
}

type loadKey[K comparable] struct {
	commits uint64
	key     K
}

// Read loads data with a query that takes no arguments.
func Read[T any](ctx context.Context, query func(context.Context) (T, error)) *Data[T] {
	return ReadBy(ctx, rx.Const(struct{}{}), func(ctx context.Context, _ struct{}) (T, error) { return query(ctx) })
}

// ReadNow is Read for the little that the first drawing already needs, such as the menu as somebody
// arranged it: drawn a moment later it would change before their eyes. It asks before it returns, so the
// query has to be quick. When that fails, the data comes as with Read.
func ReadNow[T any](ctx context.Context, query func(context.Context) (T, error)) *Data[T] {
	d := Read(ctx, query)
	if value, err := query(ctx); err == nil && d.last.Peek() == nil {
		d.last.Set(&value)
	}
	return d
}

// ReadBy loads data with a query that depends on a value, such as the period or the open record.
// It loads again when the value changes.
func ReadBy[K comparable, T any](ctx context.Context, by rx.Getter[K], query func(context.Context, K) (T, error)) *Data[T] {
	commits := Use(ctx).refresh.version
	source := func(t *rx.Track) loadKey[K] { return loadKey[K]{commits.Get(t), by(t)} }
	d := &Data[T]{last: rx.New[*T](nil)}
	d.resource = rx.NewResourceSource(ctx, source, func(ctx context.Context, k loadKey[K]) (T, error) {
		return query(ctx, k.key)
	})
	rx.WatchSync(ctx, func(t *rx.Track) {
		if value, ok := d.resource.Data(t); ok {
			d.last.Set(&value)
		}
	})
	rx.OnCleanup(ctx, func() {
		var zero T
		d.last.Set(nil)
		d.resource.Mutate(zero)
	})
	return d
}

// Get returns the data, and whether there is any yet.
func (d *Data[T]) Get(t *rx.Track) (T, bool) {
	if last := d.last.Get(t); last != nil {
		return *last, true
	}
	var zero T
	return zero, false
}

// Ready reports that there is data.
func (d *Data[T]) Ready(t *rx.Track) bool { return d.last.Get(t) != nil }

// Peek returns the data without following it, for use in event handlers.
func (d *Data[T]) Peek() T {
	value, _ := d.Get(rx.Untracked())
	return value
}

// Reload asks again, for a "Try again" button.
func (d *Data[T]) Reload() { d.resource.Refetch() }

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
		ready: o.Data.Ready, err: o.Data.resource.Err, again: o.Data.Reload, lines: o.Lines, none: o.EmptyView,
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
	problem := func(ctx context.Context) h.Node { return loadFailed(ctx, l.err(rx.Untracked()), l.again) }
	return h.Key(l.state, func(ctx context.Context, s loadState) h.Node {
		switch s {
		case failed:
			return problem(ctx)
		case empty:
			return EmptyState(ctx, *l.none)
		case ready:
			return h.Fragment(h.If(func(t *rx.Track) bool { return l.err(t) != nil }, problem), l.view(ctx))
		}
		return widgets.Skeleton(ctx, widgets.SkeletonOpts{Lines: max(l.lines, 1)})
	})
}

func loadFailed(ctx context.Context, err error, retry func()) h.Node {
	return Notice(ctx, widgets.AlertOpts{
		Tone: widgets.ToneDanger, Live: true, Title: kit.Msg("web.load.failed"), Text: kit.Lit(Use(ctx).Problem(err)),
		Actions: []widgets.Action{{ID: "retry", Label: kit.Msg("web.load.retry"), Variant: kit.Secondary, OnClick: retry}},
	})
}
