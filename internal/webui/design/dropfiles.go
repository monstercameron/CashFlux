// SPDX-License-Identifier: MIT

package design

import (
	"context"
	"slices"
	"strings"

	"github.com/monstercameron/GoWebFrameWerks/css"
	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/rx"
	"github.com/monstercameron/GoWebFrameWerks/web/device"

	"github.com/monstercameron/GoWebFrameWidgets/ds"
	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"
)

// DropOpts let a person drop files anywhere on a page. They are added as by PickFiles, which the page
// needs as well, because dropping is only possible with a mouse. A file that is added shows up in the
// list of the page and has no line here; one that waits or was refused has.
type DropOpts struct {
	// Label stands on the veil while files are over the page: "Drop to add".
	PickFilesOpts
	// When says whether files can be dropped now. Nil: always. While a drawer is open the page rests.
	When rx.Getter[bool]
}

var (
	// The two parts take their places in the column of the page.
	dropPlace = ds.Lazy{Build: func() css.Sheet { return css.Style(css.Decls("display: contents")) }}
	// The veil lies over everything, so that leaving it is leaving the window. What is in it must not
	// take the pointer from it.
	dropVeil = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("position: fixed; inset: 0; z-index: var(--fw-z-overlay); display: grid; padding: var(--fw-space-md); background: color-mix(in srgb, var(--fw-bg) 78%, transparent)"))
	}}
	dropFrame = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("display: grid; place-items: center; border: var(--fw-border-width-strong) dashed var(--fw-blue); border-radius: var(--fw-radius-lg); pointer-events: none"))
	}}
	dropWords = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("padding: var(--fw-space-sm) var(--fw-space-lg); border-radius: var(--fw-radius-md); background: var(--fw-surface-elev); box-shadow: var(--fw-shadow-md); font-family: var(--fw-font-display); font-size: var(--fw-text-xl); font-weight: var(--fw-weight-semibold); color: var(--fw-fg)"))
	}}
)

// dropFiles is the veil and the lines of the files that are not added yet.
func dropFiles(ctx context.Context, o DropOpts) h.Node {
	p := newFilePicker(ctx, o.PickFilesOpts)
	p.brief = true
	over, own, place := rx.New(false), false, &h.ElRef{}
	hide := func(h.Event) { over.Set(false) }
	return h.Div(dropPlace.Sheet(), h.Data("drop", ""), h.Ref(place),
		// What a person drags from the page itself, such as a row or some text, is no file. The browser
		// says what is dragged only in dataTransfer.types, which Werks does not pass on
		// (monstercameron/GoWebFrameWerks#244).
		h.OnWindow("dragstart", func(h.Event) { own = true }), h.OnWindow("dragend", func(h.Event) { own = false }),
		h.OnWindow("dragenter", func(h.Event) {
			if !own && (o.When == nil || o.When(rx.Untracked())) && !place.Closest("[inert]").IsConnected() {
				over.Set(true)
			}
		}),
		h.If(func(t *rx.Track) bool { return len(p.files.Get(t)) > 0 }, func(ctx context.Context) h.Node {
			return Rows(ctx, RowsOpts{Plain: true, Label: o.Label, Rows: p.rows})
		}),
		h.If(over.Get, func(ctx context.Context) h.Node {
			return h.Div(dropVeil.Sheet(), onScreen(), h.Data("veil", ""), h.Aria("hidden", "true"),
				h.OnDragOver(func(e h.Event) { e.PreventDefault() }), h.OnDragLeave(hide),
				h.OnPointerMove(hide), // no pointer moves while something is dragged
				h.OnDrop(func(e h.Event) {
					e.PreventDefault()
					over.Set(false)
					files := device.FilesFromDrop(e)
					if !o.Multiple && len(files) > 1 {
						files = files[:1]
					}
					p.add(files)
				}),
				h.Div(dropFrame.Sheet(), h.Span(dropWords.Sheet(), o.Label.Node(ctx))))
		}))
}

// accepts reports whether a file is of a kind in the list that a file field takes: "image/*,.pdf".
// A file field asks the browser to look; a drop anywhere else has nobody who does.
func accepts(list string, file device.File) bool {
	if strings.TrimSpace(list) == "" {
		return true
	}
	name, kind := strings.ToLower(file.Name), strings.ToLower(file.Type)
	return slices.ContainsFunc(strings.Split(strings.ToLower(list), ","), func(want string) bool {
		want = strings.TrimSpace(want)
		if family, all := strings.CutSuffix(want, "/*"); all {
			return strings.HasPrefix(kind, family+"/")
		}
		return want != "" && (strings.HasPrefix(want, ".") && strings.HasSuffix(name, want) || kind == want)
	})
}

// dismiss takes the line of a refused file away.
func (p *filePicker) dismiss(id string) widgets.Action {
	return widgets.Action{ID: "dismiss", Label: kit.Msg("web.file.dismiss"), Variant: kit.Ghost, OnClick: func() {
		p.files.Update(func(all []picked) []picked {
			return slices.DeleteFunc(slices.Clone(all), func(file picked) bool { return file.id == id })
		})
	}}
}
