// SPDX-License-Identifier: MIT

package design

import (
	"context"

	"github.com/monstercameron/GoWebFrameWerks/app"
	"github.com/monstercameron/GoWebFrameWerks/css"
	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/ds"
	"github.com/monstercameron/GoWebFrameWidgets/kit"

	"github.com/monstercameron/CashFlux/internal/stopgap"
)

// PhotoOpts parameterises Photo.
type PhotoOpts struct {
	// ID is the file, and Load reads it from the files the household keeps.
	ID   string
	Load func(ctx context.Context, id string) (PickedFile, error)
	// Name is what the photo shows. Leave it out beside text that says the same.
	Name kit.Text
	// Wide fills the width it gets. Otherwise the photo is as high as a line with a note below it.
	Wide bool
	// Else stands there when the file cannot be read or drawn. Nil: nothing does.
	Else func(context.Context) h.Node
}

var (
	photoFrame = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("display: block; flex: none; overflow: hidden; width: 2.5rem; aspect-ratio: 1; border-radius: var(--fw-radius-sm); background: var(--fw-surface-alt)"),
			css.AttrSel(`[data-wide="true"]`, css.Decls("width: 100%; aspect-ratio: 16 / 9; border-radius: var(--fw-radius-md)")))
	}}
	photoImage = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("display: block; width: 100%; height: 100%; object-fit: cover"))
	}}
)

// Photo shows the photo of a record. Its place is there before the file is, so nothing moves when it
// comes. A file that is missing or damaged, or that the browser cannot draw, gives the place back.
func Photo(ctx context.Context, o PhotoOpts) h.Node {
	address, gone := rx.New(h.PreviewURL{}), rx.New(false)
	app.Go(ctx, func(ctx context.Context) {
		file, err := o.Load(ctx, o.ID)
		if ctx.Err() != nil {
			return
		}
		if err == nil {
			address.Set(stopgap.PreviewPicture(ctx, file.MIME, file.Data))
		}
		gone.Set(address.Peek().IsZero())
	})
	alt := h.Attr("alt", "")
	if !o.Name.Zero() {
		alt = o.Name.Attr(ctx, "alt")
	}
	other := o.Else
	if other == nil {
		other = func(context.Context) h.Node { return h.Fragment() }
	}
	return h.IfElse(gone.Get, other, func(context.Context) h.Node {
		return h.Span(photoFrame.Sheet(), h.Data("photo", o.ID), h.Data("wide", boolText(o.Wide)),
			h.If(func(t *rx.Track) bool { return !address.Get(t).IsZero() }, func(context.Context) h.Node {
				return h.Img(photoImage.Sheet(), h.SrcPreview(address.Peek()), alt, h.Attr("loading", "lazy"), h.Attr("decoding", "async"), h.OnError(func(h.Event) { gone.Set(true) }))
			}))
	})
}
