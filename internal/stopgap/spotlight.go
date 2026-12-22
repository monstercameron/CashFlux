// SPDX-License-Identifier: MIT

package stopgap

import (
	"context"

	"github.com/monstercameron/GoWebFrameWerks/css"
	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/router"
	"github.com/monstercameron/GoWebFrameWerks/rx"
	"github.com/monstercameron/GoWebFrameWerks/web/observers"

	"github.com/monstercameron/GoWebFrameWidgets/ds"
	"github.com/monstercameron/GoWebFrameWidgets/kit"
)

// Spotlight points at a control without blocking the page: a ring round the
// control and a short note that says what it is. Help and the assistant use it to
// answer "where do I do that?". Make one for the app, put Target on the controls
// that can be pointed at and Note once in the shell.
//
// Stands in for monstercameron/GoWebFrameWidgets#186.
type Spotlight struct {
	target *rx.Signal[string]
	text   *rx.Signal[string]
	calm   rx.Getter[bool]
}

var (
	spotlightRing = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.AttrSel(`[data-spotlight="on"]`, css.Decls("outline: var(--fw-border-width-accent) solid var(--fw-focus); outline-offset: var(--fw-focus-offset); box-shadow: var(--fw-shadow-glow); border-radius: var(--fw-radius-md)")))
	}}
	spotlightNote = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("position: fixed; inset-inline: 0; bottom: calc(var(--fw-space-lg) + env(safe-area-inset-bottom)); z-index: var(--fw-z-toast); display: flex; align-items: center; gap: var(--fw-space-sm); width: fit-content; max-width: min(var(--fw-size-measure), 92vw); margin-inline: auto; padding: var(--fw-pad-inset-sm); background: var(--fw-surface-elev); color: var(--fw-fg); border: var(--fw-line-default); border-radius: var(--fw-radius-lg); box-shadow: var(--fw-shadow-float); font-family: var(--fw-font-body); font-size: var(--fw-text-md)"),
			css.Media(ds.BelowMD, css.Decls("bottom: calc(var(--fw-touch-target) + var(--fw-space-xl) + env(safe-area-inset-bottom))")))
	}}
)

// NewSpotlight returns a spotlight that is off. It goes off by itself when the
// reader leaves the page it was pointing at.
func NewSpotlight(ctx context.Context) *Spotlight {
	s := &Spotlight{target: rx.New(""), text: rx.New(""), calm: observers.ReducedMotion(ctx)}
	if rc := router.From(ctx); rc != nil {
		page := rc.Path(rx.Untracked())
		rx.WatchSync(ctx, func(t *rx.Track) {
			if path := rc.Path(t); path != page {
				page = path
				s.Clear()
			}
		})
	}
	return s
}

// Point rings the control with this target ID and shows text in the note.
func (s *Spotlight) Point(id, text string) {
	s.text.Set(text)
	s.target.Set(id)
}

// Clear puts the spotlight away.
func (s *Spotlight) Clear() { s.Point("", "") }

// Target goes on a control that can be pointed at.
func (s *Spotlight) Target(id string) h.Item {
	return h.Group(spotlightRing.Sheet(),
		h.BindAttr("data-spotlight", func(t *rx.Track) string {
			if id != "" && s.target.Get(t) == id {
				return "on"
			}
			return ""
		}),
		h.Attach(func(t *rx.Track, el *h.ElRef) func() {
			if id != "" && s.target.Get(t) == id {
				behavior := "smooth"
				if s.calm(rx.Untracked()) {
					behavior = "auto"
				}
				el.ScrollIntoView(h.ScrollOpts{Behavior: behavior, Block: "center"})
			}
			return nil
		}))
}

// Note renders the note while the spotlight is on. It is a status, not a dialog:
// a screen reader reads it once and focus stays where it was.
func (s *Spotlight) Note(ctx context.Context, close kit.Text) h.Node {
	// The live region stays in the page, so that text arriving in it is read out.
	return h.Div(h.Role("status"), h.If(func(t *rx.Track) bool { return s.text.Get(t) != "" }, func(ctx context.Context) h.Node {
		return h.Div(spotlightNote.Sheet(), h.Span(h.Text(s.text.Get)),
			kit.Button(ctx, kit.ButtonOpts{Common: kit.Common{Size: kit.SizeSm}, Label: close, Icon: "×", IconOnly: true, Variant: kit.Ghost, OnClick: s.Clear}))
	}))
}
