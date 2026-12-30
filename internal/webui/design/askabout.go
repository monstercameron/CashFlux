// SPDX-License-Identifier: MIT

package design

import (
	"context"
	"fmt"
	"sync/atomic"

	"github.com/monstercameron/GoWebFrameWerks/css"
	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/ds"
)

// followed is what the kernel says about a draft that a person is still changing.
type followed[R any] struct {
	// said is the newest answer. It stays while the next one is worked out, and is empty when that
	// fails: a draft that cannot be judged yet is no error.
	said *rx.Signal[R]
	// settled is true while said is about the draft as it stands.
	settled *rx.Signal[bool]
}

// hearing collects what an answer changes besides the words that it returns.
type hearing struct{ then []func() }

type hearingKey struct{}

// WhenHeard does something together with the answer that is being worked out in ctx, such as showing the amounts that
// it is about. When another question has taken its place it is never done. Such an answer can come last on a slow
// computer, and what it changed by itself would stay until somebody types. Outside of a question it is done at once.
func WhenHeard(ctx context.Context, do func()) {
	if answer, ok := ctx.Value(hearingKey{}).(*hearing); ok {
		answer.then = append(answer.then, do)
		return
	}
	do()
}

// askAbout asks about a draft at once and again whenever it has rested, and after every commit.
// changed follows the draft, and ask reads it.
func askAbout[R any](ctx context.Context, changed func(*rx.Track), ask func(context.Context) (R, error)) followed[R] {
	return askAboutWith(ctx, *new(R), false, changed, ask)
}

// askAboutWith seeds the initial answer when the opener already computed it (preventing a one-frame
// layout shift in drawers such as Goals > Set aside) and still refreshes after edits and commits.
func askAboutWith[R any](ctx context.Context, initial R, hasInitial bool, changed func(*rx.Track), ask func(context.Context) (R, error)) followed[R] {
	type about struct {
		change uint64
		answer R
		heard  *hearing // nil before anything was asked
	}
	f := followed[R]{said: rx.NewEqual(initial, nil), settled: rx.New(hasInitial)}
	var change atomic.Uint64
	turn, commits := rx.New(1), Use(ctx).Commits
	rest := rx.Debounce(ctx, restBeforeOptions, func() { turn.Set(turn.Peek() + 1) })
	first := true
	rx.WatchSync(ctx, func(t *rx.Track) {
		changed(t)
		if first {
			first = false
			return
		}
		change.Add(1)
		f.settled.Set(false)
		rest()
	})
	source := func(t *rx.Track) loadKey[int] { return loadKey[int]{commits.Get(t), turn.Get(t)} }
	answers := rx.NewResourceSource(ctx, source, func(ctx context.Context, k loadKey[int]) (about, error) {
		now := change.Load() // before the draft is read: an answer may be too old, never too new
		heard := &hearing{}
		answer, err := ask(context.WithValue(ctx, hearingKey{}, heard))
		if ctx.Err() != nil {
			return about{}, ctx.Err()
		}
		if err != nil {
			answer = *new(R)
		}
		return about{now, answer, heard}, nil
	}, rx.WithKeepPrevious[about]())
	Loading(ctx, answers.IsLoading)
	var last *hearing
	rx.WatchSync(ctx, func(t *rx.Track) {
		if newest, ok := answers.Data(t); ok && newest.heard != nil && newest.change == change.Load() {
			if newest.heard != last {
				last = newest.heard
				for _, do := range last.then {
					do()
				}
			}
			f.said.Set(newest.answer)
			f.settled.Set(true)
		}
	})
	return f
}

var saysStyle = ds.Lazy{Build: func() css.Sheet {
	return css.Style(css.Decls("display: grid; gap: var(--fw-space-xs); color: var(--fw-fg-soft)"))
}}

// says draws sentences that follow a draft, each on a line, and reads them out as they change.
func says(ctx context.Context, style css.Sheet, sentences rx.Getter[[]Sentence]) h.Node {
	language := Tongue(ctx)
	return h.Div(h.Aria("live", "polite"), h.Key(func(t *rx.Track) string { return language(t) + fmt.Sprint(sentences(t)) }, func(ctx context.Context, _ string) h.Node {
		var lines []h.Item
		for _, sentence := range sentences(rx.Untracked()) {
			lines = append(lines, h.P(plainStyle.Sheet(), sentence.Nodes(ctx)))
		}
		if len(lines) == 0 {
			return h.Fragment()
		}
		return h.Div(append(lines, style)...)
	}))
}

// plainStyle takes the browser's margins from a paragraph.
var plainStyle = ds.Lazy{Build: func() css.Sheet { return css.Style(css.Decls("margin: 0; text-wrap: pretty")) }}
