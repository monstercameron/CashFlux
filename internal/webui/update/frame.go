// SPDX-License-Identifier: MIT

package update

import (
	"context"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/app"
	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/router"
	"github.com/monstercameron/GoWebFrameWerks/rx"
	"github.com/monstercameron/GoWebFrameWerks/web/observers"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// Copy is the wording of the message about a new version.
var Copy = i18n.Catalog{Messages: map[string]string{
	"web.update":                "A new version of CashFlux is ready",
	"web.update.text":           "It opens with everything you have entered.",
	"web.update.now":            "Open it",
	"web.update.later":          "Later",
	"web.update.held.typing":    "You have a form open here that is not saved. Save or close it, then open the new version.",
	"web.update.held.elsewhere": "Another CashFlux window has something that is not saved yet. Finish it there or close that window, then try again.",
	"web.update.held.unsaved":   "Your latest changes could not be saved, so this window stays as it is.",
	"web.update.held.failed":    "The new version did not open. Nothing was changed. Try again later.",
}}

// The app has first to show itself, so it looks for a new version a moment after it started, and then
// now and then, because an installed app can stay open for weeks.
const (
	afterStart  = 5 * time.Second
	often       = time.Hour
	comesBack   = 10 * time.Minute
	storedCheck = 3 * time.Second
	storedTries = 60
)

// Frame returns frame with the message about a new version above every page.
func Frame(u *Updates, frame router.LayoutFunc) router.LayoutFunc {
	return func(ctx context.Context, rc *router.Context, outlet h.Node) h.Node {
		later := rx.New(false)
		if u.release() {
			u.mu.Lock()
			u.forms = design.Use(ctx).Unsaved
			u.mu.Unlock()
			u.Listen(ctx)
			visible := observers.PageVisibility(ctx)
			app.Go(ctx, func(ctx context.Context) {
				u.RefreshStored(ctx)
				select {
				case <-time.After(afterStart):
				case <-ctx.Done():
					return
				}
				u.Look(ctx)
				// While the first visit is still caching this version, keep checking until it finishes or fails.
				if u.StoredNow(rx.Untracked()) == StoredNotYet {
					app.Go(ctx, func(ctx context.Context) {
						for range storedTries {
							select {
							case <-time.After(storedCheck):
							case <-ctx.Done():
								return
							}
							u.RefreshStored(ctx)
							if u.StoredNow(rx.Untracked()) != StoredNotYet {
								return
							}
						}
					})
				}
				rx.Every(ctx, often, func() { u.Look(ctx) })
				rx.WatchSync(ctx, func(t *rx.Track) {
					if visible(t) {
						app.Go(ctx, func(ctx context.Context) {
							u.RefreshStored(ctx)
							u.LookAgain(ctx, comesBack)
						})
					}
				})
			})
		}
		return frame(ctx, rc, h.Fragment(
			h.If(func(t *rx.Track) bool { return u.Status(t).Ready && !later.Get(t) }, func(ctx context.Context) h.Node {
				return u.message(ctx, func() { later.Set(true) })
			}),
			outlet,
		))
	}
}

func (u *Updates) message(ctx context.Context, later func()) h.Node {
	return design.Notice(ctx, widgets.AlertOpts{
		Common: kit.Common{ID: "update"}, Tone: widgets.ToneInfo, Live: true, Title: kit.Msg("web.update"),
		Text: kit.Fn(func(t *rx.Track) string {
			if held := u.Status(t).Held; held != "" {
				return i18n.T(ctx, "web.update.held."+string(held))
			}
			return i18n.T(ctx, "web.update.text")
		}),
		Actions: []widgets.Action{
			{
				ID: "now", Label: kit.Msg("web.update.now"), Variant: kit.Primary,
				OnClick: func() { app.Go(ctx, u.Update) },
				Busy:    func(t *rx.Track) bool { return u.Status(t).Busy },
			},
			{ID: "later", Label: kit.Msg("web.update.later"), Variant: kit.Ghost, OnClick: later},
		},
	})
}
