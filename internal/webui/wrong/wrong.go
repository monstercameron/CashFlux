// SPDX-License-Identifier: MIT

// Package wrong says above every page that something is saved which cannot be right, such as after a damaged
// backup was restored. The pages open without it, so that nobody has to guess why a figure is another one.
package wrong

import (
	"context"

	"github.com/monstercameron/GoWebFrameWerks/css"
	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/router"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/ds"
	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel/settings"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

var aboveStyle = ds.Lazy{Build: func() css.Sheet {
	return css.Style(css.Decls("container-type: inline-size; margin-block-end: var(--fw-space-lg)"))
}}

// href is where Settings lists everything that cannot be right.
const href = "/settings?view=data&open=check"

// Query returns what cannot be right.
type Query func(ctx context.Context) ([]settings.Wrong, error)

// Frame returns frame with the message above every page. While all is well it shows nothing.
func Frame(query Query, frame router.LayoutFunc) router.LayoutFunc {
	return func(ctx context.Context, rc *router.Context, outlet h.Node) h.Node {
		found := design.Read(ctx, query)
		things := func(t *rx.Track) []settings.Wrong {
			now, _ := found.Get(t) // while it is not known, or cannot be read, the page under it says what is
			return now
		}
		message := h.If(func(t *rx.Track) bool { return len(things(t)) > 0 }, func(ctx context.Context) h.Node {
			return h.Div(aboveStyle.Sheet(), design.Banner(ctx, widgets.BannerOpts{
				Common: kit.Common{ID: "wrong"}, Tone: widgets.ToneWarning, WrapActions: true,
				Text:      kit.Fn(func(t *rx.Track) string { return says(ctx, things(t)) }),
				LinkLabel: kit.Msg("web.wrong.look"), LinkHref: href,
			}))
		})
		return frame(ctx, rc, h.Fragment(message, outlet))
	}
}

// says is one sentence for one thing, and the number of them for several.
func says(ctx context.Context, things []settings.Wrong) string {
	switch len(things) {
	case 0:
		return ""
	case 1:
		return Sentence(ctx, things[0])
	}
	return design.Plural(ctx, "web.wrong.several", len(things))
}

// Sentence says what cannot be right about a thing and what the pages do without it.
func Sentence(ctx context.Context, thing settings.Wrong) string {
	if thing.Kind == settings.WrongSaved {
		return i18n.T(ctx, "web.wrong.saved."+thing.Name)
	}
	if thing.Name == "" {
		return i18n.T(ctx, "web.wrong."+string(thing.Kind)+".noName")
	}
	return i18n.T(ctx, "web.wrong."+string(thing.Kind), design.Named("name", thing.Name))
}
