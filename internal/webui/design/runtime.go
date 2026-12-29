// SPDX-License-Identifier: MIT

package design

import (
	"context"
	"sync"
	"sync/atomic"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/rx"
	"github.com/monstercameron/GoWebFrameWerks/web/storage"

	"github.com/monstercameron/CashFlux/internal/kernel"
)

// Runtime is what the shared parts need from the running app. The shell provides it once.
type Runtime struct {
	Kernel *kernel.Kernel
	// Commits goes up after every commit, whoever made it. Loaded data is read again when
	// it does, once the command that made it is through.
	Commits *rx.Signal[uint64]
	// Alerts goes up instead of Commits when a commit changed only alerts. ReadAlertsBy follows both. Nil
	// when there are none.
	Alerts *rx.Signal[uint64]
	// Days goes up when a new day may have begun. Nil when nobody watches the clock: Today then follows
	// the commits only.
	Days *rx.Signal[uint64]
	// Toasts shows what came of a command. Provide makes it.
	Toasts *Toaster
	// Problem returns the wording for an error from the kernel.
	Problem func(error) string
	// Notices returns the wording for what a command set off, such as a task that closed itself.
	Notices func([]kernel.Notice) string
	// app lives as long as the app, so that saving does not stop when a drawer closes.
	app     context.Context
	refresh *refresh
	// dock is how high the inside of the dock is, in pixels.
	dock *rx.Signal[float64]
	// bar is how high the header is, without the line below it.
	bar *rx.Signal[float64]
	// barEnd is how wide the trailing controls of the header are, in pixels.
	barEnd *rx.Signal[float64]
	// bottom is how high the bottom bar is on a phone.
	bottom *rx.Signal[float64]
	// drafts has a question for every part of the page that can hold something unsaved.
	drafts sync.Map
	// reads has everything on the page that loads (Loading), so that tests can wait until it is there.
	reads sync.Map
	// motions is what the app remembers about its movements.
	motions *motions
	// singleKey controls whether single-key shortcuts (n, /, g, ?, [, ]) are active for this browser.
	singleKey *storage.StoredSignal[bool]
	// trail knows the page that somebody came from.
	trail *trail
	// wayBacks holds active per-page WayBack trackers so Drawer close can return from a form to its record.
	wayBacks sync.Map
	// keys buffers typing and keeps Space/Enter neutral while a new form drawer loads.
	keys        *keyHold
	openDrawers atomic.Int64
	presses     presses
	keyPresses  keyPresses
	// CannotSave reports that this window cannot save at the moment, so that no message says that a change is
	// saved. Nil means that it always can.
	CannotSave rx.Getter[bool]
	// Visit runs a command that records a visit, one window at a time. When nil, pages do not record
	// visits on mount.
	Visit func(ctx context.Context, do func(context.Context) (kernel.Receipt, error)) (kernel.Receipt, error)
	// Helper runs a background suggestion job that may ask an external service, one window at a time.
	// When nil, pages do not start it on mount.
	Helper func(ctx context.Context, do func(context.Context) (kernel.Receipt, error)) (kernel.Receipt, error)
	// InSteps lets a Stage draw one part after another outside of a browser too, for tests. The next part
	// comes with Stage.ExpandAll, such as when somebody prints.
	InSteps bool
}

var runtimeKey = rx.NewKey[*Runtime]()

// Provide makes a Runtime available to every part below ctx.
func Provide(ctx context.Context, r *Runtime) context.Context {
	ctx = withTongue(ctx)
	r.refresh = newRefresh(ctx, r)
	r.Toasts, r.dock, r.bar, r.barEnd, r.bottom = newToaster(ctx), rx.New(0.0), rx.New(0.0), rx.New(0.0), rx.New(0.0)
	r.singleKey = storage.LocalSignal(ctx, "cashflux.singleKeys", true)
	r.keys, r.trail = &keyHold{}, &trail{}
	ctx, r.motions = withMotions(rx.Provide(ctx, runtimeKey, r))
	r.app = ctx
	r.followSaving(ctx)
	r.followOffer(ctx)
	return ctx
}

// Today is the household's day, the one that everything on the page was worked out on. It is the only way for
// a page to ask what day it is: whoever reads it with its track follows when a new day begins, together with
// the data, so that no title says March over figures of April.
func (r *Runtime) Today(t *rx.Track) time.Time { return r.refresh.day.Get(t) }

// Today is Runtime.Today for a part that is drawn again whenever its data comes, such as a row or a sentence
// about a record. The day is there before the data of a new day, so such a part never needs the day from
// other data, which can come later.
func Today(ctx context.Context) time.Time { return Use(ctx).Today(rx.Untracked()) }

// Use returns the Runtime. It panics when the shell did not provide one, which a test of any
// page would show.
func Use(ctx context.Context) *Runtime { return rx.MustUse(ctx, runtimeKey) }
