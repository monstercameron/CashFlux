// SPDX-License-Identifier: MIT

package design

import (
	"context"
	"maps"
	"reflect"
	"slices"
	"strconv"
	"sync"
	"sync/atomic"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/rx"
)

// Anew draws a form or a step that is open, and draws it again when what it was made from is no longer
// what the books say, or the app writes in another language or style of days: its fields, choices, sums and
// words are then those that one has that is opened now.
// What a person typed or chose in an Editor stays, and so do the caret and what Remembered holds. Everything that
// takes an answer once belongs into it. While something is being saved it waits.
//
// now is the answer. same says that two of them look alike here; nil compares everything. A part that
// follows its answer by itself only asks whether there is still something to show, see StillThere.
func Anew[T any](ctx context.Context, now rx.Getter[T], same func(a, b T) bool, draw func(context.Context, T) h.Node) h.Node {
	if same == nil {
		same = Same[T]
	}
	return anew(ctx, func(t *rx.Track) any { return now(t) },
		func(a, b any) bool { return same(as[T](a), as[T](b)) },
		func(ctx context.Context, answer any) h.Node { return draw(ctx, as[T](answer)) })
}

// as is an answer of Anew as what it is. One that is an interface may hold nothing.
func as[T any](answer any) T {
	out, _ := answer.(T)
	return out
}

// anew is Anew for every kind of answer: the program has the code of a generic function once for each of them.
func anew(ctx context.Context, now rx.Getter[any], same func(a, b any) bool, draw func(context.Context, any) h.Node) h.Node {
	around, k := ctx, keptIn(ctx).inner(ctx)
	drawn, turn := &guarded[any]{value: now(rx.Untracked())}, rx.New(0)
	tongue := Tongue(ctx)
	written := tongue(rx.Untracked())
	rx.WatchSync(ctx, func(t *rx.Track) {
		next, writes := now(t), tongue(t)
		if k.held.Get(t) > 0 || writes == written && same(drawn.get(), next) {
			return
		}
		written = writes
		k.keep() // before the form that is there leaves
		drawn.set(next)
		turn.Set(turn.Peek() + 1)
	})
	return h.Key(turn.Get, func(ctx context.Context, _ int) h.Node {
		ctx = context.WithValue(branch{ctx, around}, keptKey{}, k)
		return h.WithContext(ctx, draw(ctx, drawn.get())) // also for what stands under a condition
	})
}

// branch is the context of a branch, with what was put into the one around it: the renderer gives a branch
// one of its own without that.
type branch struct {
	context.Context
	around context.Context
}

func (b branch) Value(key any) any {
	if found := b.Context.Value(key); found != nil {
		return found
	}
	return b.around.Value(key)
}

// Same reports that two answers are alike in everything.
func Same[T any](a, b T) bool { return reflect.DeepEqual(a, b) }

// StillThere reports that two answers are alike for a part that follows them by itself: both have
// something to show, or both have the same reason for showing nothing.
func StillThere(a, b error) bool {
	return (a == nil) == (b == nil) && (a == nil || a.Error() == b.Error())
}

// Follow is what an open drawer shows, as it changes. about says whether an answer is about what the drawer
// was opened for: it slides out after that has left the address, and keeps what it showed until then.
func (d *Data[T]) Follow(ctx context.Context, about func(T) bool) rx.Getter[T] {
	last := rx.NewEqual(d.Peek(), nil)
	rx.WatchSync(ctx, func(t *rx.Track) {
		if now, ok := d.Get(t); ok && about(now) {
			last.Set(now)
		}
	})
	return last.Get
}

// Remembered is something that stays when Anew draws again what is around it: the step somebody has reached, or a
// choice that no Editor holds. Outside Anew make is called each time. name sets it apart from others.
func Remembered[P any](ctx context.Context, name string, make func() P) P {
	return remember(ctx, keptIn(ctx), "own "+name, make)
}

type keptKey struct{}

// keptIn returns what stays when the part around ctx is drawn again, or nil when it never is.
func keptIn(ctx context.Context) *staying {
	k, _ := ctx.Value(keptKey{}).(*staying)
	return k
}

// staying is what stays when a part is drawn again.
type staying struct {
	// held counts the forms that are being saved. Such a form has to be there for the answer.
	held *rx.Signal[int]

	mu sync.Mutex
	// turn counts the drawings.
	turn  int
	parts map[string]any
	// drawn counts what has the same name in this drawing: a second form for the same kind of record.
	drawn map[string]int
}

func newStaying() *staying {
	return &staying{held: rx.New(0), parts: map[string]any{}, drawn: map[string]int{}}
}

// inner is what stays of an Anew inside of another one.
func (k *staying) inner(ctx context.Context) *staying { return remember(ctx, k, "anew", newStaying) }

// remember returns the part of that name in the drawing before, or a new one. A part that is left while
// what is around it stays is forgotten: a form that somebody gives up and opens again begins anew. What was never on
// the page was not left. A browser draws a part as one piece of HTML first, and where that cannot be it throws the
// drawing away and draws the part again, which then has to find what the first one found.
func remember[P any](ctx context.Context, k *staying, name string, make func() P) P {
	if k == nil {
		return make()
	}
	var shown atomic.Bool
	rx.AfterCommit(ctx, func() { shown.Store(true) })
	k.mu.Lock()
	defer k.mu.Unlock()
	turn, key := k.turn, name+" "+strconv.Itoa(k.drawn[name])
	k.drawn[name]++
	rx.OnCleanup(ctx, func() {
		k.mu.Lock()
		defer k.mu.Unlock()
		if k.turn != turn {
			return
		}
		k.drawn[name]--
		if shown.Load() {
			delete(k.parts, key)
		}
	})
	if part, ok := k.parts[key].(P); ok {
		return part
	}
	part := make()
	k.parts[key] = part
	return part
}

// keep notes what the forms hold and begins another drawing.
func (k *staying) keep() {
	k.mu.Lock()
	k.turn++
	clear(k.drawn)
	parts := slices.Collect(maps.Values(k.parts))
	k.mu.Unlock()
	for _, part := range parts {
		if part, ok := part.(interface{ keep() }); ok {
			part.keep()
		}
	}
}

// holdNow keeps what is drawn immediately, before any reactive flush can unmount it, until release runs.
func (k *staying) holdNow() (release func()) {
	if k == nil {
		return func() {}
	}
	k.held.Update(func(n int) int { return n + 1 })
	var once sync.Once
	return func() { once.Do(func() { k.held.Update(func(n int) int { return n - 1 }) }) }
}

// hold keeps what is drawn while busy.
func (k *staying) hold(ctx context.Context, busy rx.Getter[bool]) {
	if k == nil {
		return
	}
	var holds guarded[bool]
	change := func(now bool) {
		switch was := holds.swap(now); {
		case now && !was:
			k.held.Update(func(n int) int { return n + 1 })
		case was && !now:
			k.held.Update(func(n int) int { return n - 1 })
		}
	}
	rx.WatchSync(ctx, func(t *rx.Track) { change(busy(t)) })
	rx.OnCleanup(ctx, func() { change(false) })
}

// afterSearch is how long a form still waits when somebody has left a search. The press that took them away
// may be on a button of the form, which would be another one by the time they let go.
const afterSearch = 400 * time.Millisecond

// searching lets a form wait while somebody types words to find a choice: its list would close under them, and
// words that are no choice yet would be gone.
func searching(ctx context.Context, typed *rx.Signal[string]) {
	busy := rx.New(false)
	rest := rx.Debounce(ctx, afterSearch, func() { busy.Set(typed.Peek() != "") })
	rx.WatchSync(ctx, func(t *rx.Track) {
		if typed.Get(t) != "" {
			busy.Set(true)
		} else if busy.Peek() {
			rest()
		}
	})
	keptIn(ctx).hold(ctx, busy.Get)
}

// RememberedChoice is a choice that no Editor holds. It follows what the books have until somebody chooses.
func RememberedChoice[V comparable](ctx context.Context, name string, now V) *rx.Signal[V] {
	k := Remembered(ctx, name, func() *keptChoice[V] { return &keptChoice[V]{value: rx.New(now), from: now} })
	if k.value.Peek() == k.from {
		k.value.Set(now)
	}
	k.from = now
	return k.value
}

type keptChoice[V comparable] struct {
	value *rx.Signal[V]
	from  V
}
