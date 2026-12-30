// SPDX-License-Identifier: MIT

package design

import (
	"context"
	"slices"
	"strconv"

	"github.com/monstercameron/GoWebFrameWerks/css"
	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/ds"
	"github.com/monstercameron/GoWebFrameWidgets/kit"
)

// slimPicture is a picture in layers without room for words on its bands. It has a list below it with
// the name and the note of each band, and only the last mark has words.
const slimPicture = "(max-width: 29.99rem)"

// faintBand is a band while another one is picked in the list. In a wide picture there is no list, and
// nothing that could be picked.
var faintBand = css.Container(slimPicture, css.AttrSel(`[data-on="false"]`, css.Decls("opacity: 0.25")))

var bandTurns = css.Media("(prefers-reduced-motion: no-preference)", css.Transition("opacity var(--fw-duration-fast) var(--fw-ease)"))

var (
	keyThin  = ds.Lazy{Build: func() css.Sheet { return css.Style(css.Container(slimPicture, css.Decls("display: none"))) }}
	bandList = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("display: none; margin: 0; padding: var(--fw-space-sm) 0 0; list-style: none"), css.Container(slimPicture, css.Decls("display: grid")))
	}}
	bandButton = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("display: flex; flex-wrap: wrap; align-items: center; gap: 0 var(--fw-space-sm); box-sizing: border-box; width: 100%; min-height: var(--fw-touch-target); margin: 0; padding: var(--fw-space-2xs) var(--fw-space-xs); border: none; border-radius: var(--fw-radius-sm); background: none; font: inherit; font-size: var(--fw-text-md); line-height: var(--fw-leading-tight); text-align: start; color: var(--fw-fg); cursor: pointer"),
			css.AttrSel(`[aria-pressed="true"]`, css.Decls("background: var(--fw-subtle-hover); font-weight: var(--fw-weight-semibold)")), ds.FocusRing)
	}}
	bandName = ds.Lazy{Build: func() css.Sheet { return css.Style(css.Decls("flex: 1 1 8rem; min-width: 0; overflow-wrap: anywhere")) }}
	bandNote = ds.Lazy{Build: func() css.Sheet { return css.Style(css.Decls("color: var(--fw-muted)")) }}
)

// bandEntry is a band as the list below a slim picture has it.
type bandEntry struct {
	id, name, note string
	ink            Ink
}

// entries are the bands from the top of the picture to its foot. One that is alone needs no list.
func (b *bandsPicture) entries(t *rx.Track) []bandEntry {
	var over, below []bandEntry
	for _, l := range b.layers(t) {
		e := bandEntry{id: l.band.ID, name: l.band.Name, note: l.band.Note, ink: l.band.Ink}
		if len(over) < len(bandsOf(b.Bands, t)) {
			over = append(over, e)
		} else {
			below = append(below, e)
		}
	}
	slices.Reverse(over)
	if all := append(over, below...); len(all) > 1 {
		return all
	}
	return nil
}

// stands reports that a band is drawn in full: it is the picked one, or none is.
func (b *bandsPicture) stands(t *rx.Track, picked, id string) bool {
	return picked == "" || picked == id || !slices.ContainsFunc(b.entries(t), func(e bandEntry) bool { return e.id == picked })
}

// legend is the list below a slim picture. Pressing a band lets the others step back, and pressing it
// again brings them back.
func (b *bandsPicture) legend(picked *rx.Signal[string]) h.Node {
	return h.If(func(t *rx.Track) bool { return len(b.entries(t)) > 0 }, func(ctx context.Context) h.Node {
		return h.Ul(bandList.Sheet(), h.Role("list"), kit.Msg("web.picture.bands").Attr(ctx, "aria-label"), h.Data("bands", ""),
			h.ForSlice(b.entries, func(e bandEntry) string { return e.id }, func(a, z bandEntry) bool { return a == z }, func(_ context.Context, item rx.Read[bandEntry], _ rx.Read[int]) h.Node {
				id := item.Peek().id
				return h.Li(h.Button(bandButton.Sheet(), h.Type("button"), keepOnPaper(), h.BindAttr("aria-pressed", func(t *rx.Track) string { return boolText(picked.Get(t) == id) }),
					h.OnClick(func(h.Event) {
						if picked.Peek() == id {
							picked.Set("")
						} else {
							picked.Set(id)
						}
					}),
					h.Span(keyDot.Sheet(), h.Aria("hidden", "true"), h.BindAttr("data-ink", func(t *rx.Track) string { return strconv.Itoa(int(item.Get(t).ink)) })),
					h.Span(bandName.Sheet(), h.Text(func(t *rx.Track) string { return item.Get(t).name })), h.T(" "),
					h.Span(bandNote.Sheet(), h.Text(func(t *rx.Track) string { return item.Get(t).note }))))
			}))
	})
}
