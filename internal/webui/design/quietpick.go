// SPDX-License-Identifier: MIT

package design

import (
	"context"
	"strings"

	"github.com/monstercameron/GoWebFrameWerks/a11y"
	"github.com/monstercameron/GoWebFrameWerks/css"
	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/rx"
	"github.com/monstercameron/GoWebFrameWerks/web/device"
	"github.com/monstercameron/GoWebFrameWerks/web/observers"

	"github.com/monstercameron/GoWebFrameWidgets/ds"
	"github.com/monstercameron/GoWebFrameWidgets/kit"
)

// PickFilesQuiet is PickFiles as one quiet line in the body font that still accepts a dropped file
// or a press, for a record where a file is rare (such as a receipt on a transaction).
func PickFilesQuiet(ctx context.Context, o PickFilesOpts) h.Node {
	p := newFilePicker(ctx, o)
	touch := observers.MatchMedia(ctx, ds.Coarse)
	photos := o.Accept == "" || strings.Contains(o.Accept, "image")
	return h.Div(ds.ColStack, onScreen(),
		p.quietZone(ctx),
		h.If(func(t *rx.Track) bool { return photos && touch(t) }, p.camera),
		h.If(func(t *rx.Track) bool { return len(p.files.Get(t)) > 0 }, func(ctx context.Context) h.Node {
			return Rows(ctx, RowsOpts{Plain: true, Label: o.Label, Rows: p.rows})
		}))
}

func (p *filePicker) quietZone(ctx context.Context) h.Node {
	id := a11y.UseID(ctx, "qdrop")
	reset, over := rx.New(uint64(0)), rx.New(false)
	in := []h.Item{
		quietDropInput.Sheet(),
		h.ID(id + "-input"),
		h.Type("file"),
		p.Label.Attr(ctx, "aria-label"),
		h.Aria("describedby", id+"-hint"),
		device.BindFiles(func(files []device.File) {
			over.Set(false)
			p.take(ctx, reset)(files)
		}),
		h.OnDragEnter(func(h.Event) { over.Set(true) }),
		h.OnDragLeave(func(h.Event) { over.Set(false) }),
		h.OnDrop(func(h.Event) { over.Set(false) }),
	}
	if p.Accept != "" {
		in = append(in, h.Attr("accept", p.Accept))
	}
	if p.Multiple {
		in = append(in, h.Multiple(true))
	}
	input := h.Key(reset.Get, func(context.Context, uint64) h.Node {
		return h.Input(in...)
	})
	var lead h.Node = h.Fragment()
	if draw := signFor(ctx, p.Label); draw != nil {
		lead = draw(ctx)
	}
	return h.Div(
		quietDropStyle.Sheet(),
		dropFocus.Sheet(),
		h.Data("quiet-drop", ""),
		h.BindAttr("data-over", func(t *rx.Track) string { return boolText(over.Get(t)) }),
		lead,
		h.Span(quietDropLabel.Sheet(), p.Label.Node(ctx)),
		h.Span(ds.SrOnly, h.ID(id+"-hint"), kit.Msg("web.file.drop").Node(ctx)),
		input,
	)
}

var (
	quietDropStyle = ds.Lazy{Build: func() css.Sheet {
		return css.Style(
			css.Decls("position: relative; display: flex; align-items: center; gap: var(--fw-space-xs); box-sizing: border-box; min-width: 0; min-height: var(--fw-control-icon); padding: var(--fw-space-xs) var(--fw-space-sm); border: var(--fw-line-subtle); border-radius: var(--fw-radius-sm); background: none; font-family: var(--fw-font-body); font-size: var(--fw-text-md); color: var(--fw-muted); text-align: start"),
			css.AttrSel(`[data-over="true"]`, css.Decls("background: var(--fw-accent-tint); border-color: var(--fw-blue); color: var(--fw-fg)")),
			css.FocusWithin(css.Decls("outline: var(--fw-line-focus); outline-offset: var(--fw-focus-offset)")),
			css.Media("(hover: hover)", css.Hover(css.Decls("border-color: var(--fw-border-strong); color: var(--fw-fg)"))),
			css.Media(ds.Coarse, css.Decls("min-height: var(--fw-touch-target)")),
		)
	}}
	quietDropLabel = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("min-width: 0; overflow-wrap: anywhere"))
	}}
	quietDropInput = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("position: absolute; inset: 0; width: 100%; height: 100%; margin: 0; opacity: 0; cursor: pointer"))
	}}
)
