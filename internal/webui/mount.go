// SPDX-License-Identifier: MIT

package webui

import (
	"context"
	"strings"

	"github.com/monstercameron/GoWebFrameWerks/a11y"
	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/router"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/CashFlux/internal/stopgap"
	"github.com/monstercameron/CashFlux/internal/webui/shell"
)

// mountPages registers the app's routes so the shell frame stays mounted while only the inner page
// changes with the path. Parameterised routes (such as /p/{slug}) keep their own pattern so
// PathValue works, and still keep the frame mounted across parameter changes.
func mountPages(mux *router.Mux, frame router.LayoutFunc, all []page) {
	byPath := make(map[string]router.PageFunc, len(all))
	for _, p := range all {
		fn := p.page
		if strings.ContainsRune(p.path, '{') {
			mux.Handle(p.path, keptSingle(frame, fn), router.KeepAlive())
			continue
		}
		byPath[p.path] = fn
	}
	mux.Handle("/{rest...}", keptFrame(frame, byPath), router.KeepAlive(), router.WithGuard(forwardMoved))
}

// keptFrame draws the shell once and swaps only the page inside it when the path changes.
func keptFrame(frame router.LayoutFunc, byPath map[string]router.PageFunc) router.PageFunc {
	return func(ctx context.Context, rc *router.Context) h.Node {
		disposeOnLeave(ctx)
		keepPlace(ctx, rc, stopgap.HoldPageHeight)
		return frame(ctx, rc, pageOutlet(rc, byPath))
	}
}

// pageOutlet mounts the page for the current path and replaces only that page when the path changes.
// Because a kept route does not trigger app's route-commit focus hook, it moves focus and announces
// the title after every navigation that changes the path.
func pageOutlet(fallback *router.Context, byPath map[string]router.PageFunc) h.Node {
	return h.If(rx.Const(true), func(ctx context.Context) h.Node {
		rc := router.From(ctx)
		if rc == nil {
			rc = fallback
		}
		first := true
		return keyedMount(rc.Path, func(ctx context.Context, path string) h.Node {
			page := byPath[path]
			if page == nil {
				page = shell.Lost
			}
			node := page(ctx, rc)
			if first {
				first = false
			} else {
				rx.AfterCommit(ctx, func() { a11y.MoveFocusOnRoute(ctx, "") })
			}
			return node
		})
	})
}

// keyedMount resets and remounts render(ctx, k) whenever key(t) evaluates to a new value, using
// h.IfElse (mountCond -> swapMountedBranch) instead of h.Key. GoWebFrameWerks v1.23.1 implements
// h.Key over a 1-row h.For whose fast-mount path (app.batchCreateForRowsRange) disposes and
// re-renders any row whose root is not a single fast-mountable element (such as h.Fragment).
func keyedMount[K comparable](key rx.Getter[K], render func(ctx context.Context, k K) h.Node) h.Node {
	if key == nil || render == nil {
		return h.None()
	}
	var (
		hasInit bool
		curKey  K
		parity  bool
	)
	when := func(t *rx.Track) bool {
		next := key(t)
		if !hasInit {
			hasInit, curKey = true, next
			return parity
		}
		if next != curKey {
			curKey = next
			parity = !parity
		}
		return parity
	}
	branch := func(ctx context.Context) h.Node {
		return render(ctx, curKey)
	}
	return h.IfElse(when, branch, branch)
}

// keptSingle keeps the shell mounted across parameter changes of one parameterised route, building
// its page only while the frame shows its outlet (so gate and saving keep the page unmounted while
// locked or unopened).
func keptSingle(frame router.LayoutFunc, page router.PageFunc) router.PageFunc {
	return func(ctx context.Context, rc *router.Context) h.Node {
		disposeOnLeave(ctx)
		keepPlace(ctx, rc, stopgap.HoldPageHeight)
		outlet := h.If(rx.Const(true), func(ctx context.Context) h.Node {
			live := router.From(ctx)
			if live == nil {
				live = rc
			}
			announceOnPathChange(ctx, live)
			return page(ctx, live)
		})
		return frame(ctx, rc, outlet)
	}
}

// announceOnPathChange moves focus and announces the title when a parameterised kept route changes
// path (such as /p/first to /p/second).
func announceOnPathChange(ctx context.Context, rc *router.Context) {
	if rc == nil {
		return
	}
	seen := false
	last := ""
	rx.WatchSync(ctx, func(t *rx.Track) {
		now := rc.Path(t)
		if !seen {
			seen, last = true, now
			return
		}
		if now == last {
			return
		}
		last = now
		rx.AfterCommit(ctx, func() { a11y.MoveFocusOnRoute(ctx, "") })
	})
}

// disposeOnLeave disposes a kept route's owner when navigating to a different route pattern, so no
// inactive shell and its document-level shortcuts remain alive in the background.
func disposeOnLeave(ctx context.Context) {
	owner, ok := rx.OwnerFromContext(ctx)
	if !ok || owner == nil {
		return
	}
	router.OnDeactivate(ctx, owner.Dispose)
}

// keepPlace lets the router remember how far down a page was: it begins to put the page away as soon as the
// next one is made, and only then reads the position. hold is called before that and keeps the document as high
// as it is. It is called at the start as well, because some of a page, such as its charts, may go then.
func keepPlace(ctx context.Context, rc *router.Context, hold func()) {
	navigating := false
	rx.WatchSync(ctx, func(t *rx.Track) {
		before := navigating
		navigating = rc.IsNavigating(t)
		if before != navigating {
			hold()
		}
	})
}
