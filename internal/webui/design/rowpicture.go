// SPDX-License-Identifier: MIT

package design

import (
	"context"
	"fmt"

	"github.com/monstercameron/GoWebFrameWerks/app"
	"github.com/monstercameron/GoWebFrameWerks/css"
	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/ds"

	"github.com/monstercameron/CashFlux/internal/stopgap"
)

// RowPicture is a small picture before the title of a row, such as the photo of a receipt. It is
// hidden from screen readers, because the title names the record.
type RowPicture struct {
	ID string
	// Icon stands there while nothing else does: without Load, and when the file cannot be read or is
	// not a picture.
	Icon Icon
	// Load reads the file. It is asked when the row comes near the window, and again when the row
	// comes back after it was far away.
	Load func(ctx context.Context, id string) (PickedFile, error)
}

// nearWindow is how far outside of the window pictures are read already.
const nearWindow = "400px 0px"

// pictureTurns lets a few pictures be read at once, so that a long list does not stutter.
var pictureTurns = make(chan struct{}, 3)

var (
	// It stands beside the title and the line below it. In a slim list the amount has that line.
	rowPictureStyle = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("grid-column: 1; grid-row: 1 / 3; align-self: start; display: grid; place-items: center; overflow: hidden; width: var(--fw-touch-target); height: var(--fw-touch-target); margin-inline-end: var(--fw-space-sm); border-radius: var(--fw-radius-sm); background: var(--fw-surface-alt); color: var(--fw-muted)"),
			css.Container(slimList, css.Decls("grid-row: 1")))
	}}
	rowPictureImage = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("display: block; width: var(--fw-touch-target); height: var(--fw-touch-target); object-fit: cover"))
	}}
)

// rowPicture draws the picture of a row again when that becomes another one.
func rowPicture(item rx.Read[Row]) h.Node {
	now := func(t *rx.Track) RowPicture { return newest(item.Get(t).Picture) }
	return h.Key(func(t *rx.Track) string { return fmt.Sprint(now(t).ID, " ", now(t).Icon, now(t).Load != nil) }, func(ctx context.Context, _ string) h.Node {
		picture := now(rx.Untracked())
		icon := func(ctx context.Context) h.Node { return picture.Icon.Draw(ctx) }
		frame := []h.Item{rowPictureStyle.Sheet(), h.Data("picture", ""), h.Aria("hidden", "true")}
		if picture.Load == nil {
			return h.Span(append(frame, icon(ctx))...)
		}
		near := rx.New(false)
		return h.Span(append(frame,
			h.OnMount(func(ctx context.Context, el *h.ElRef) {
				seen := stopgap.NearWindow(ctx, el, nearWindow)
				rx.WatchSync(ctx, func(t *rx.Track) { near.Set(seen(t)) })
			}),
			h.IfElse(near.Get, func(ctx context.Context) h.Node { return readPicture(ctx, picture, icon) }, icon))...)
	})
}

// readPicture shows the icon until the file is there. The address of the picture lasts as long as this
// part of the page, so a row that is far away holds none.
func readPicture(ctx context.Context, picture RowPicture, icon func(context.Context) h.Node) h.Node {
	address := rx.New(h.PreviewURL{})
	app.Go(ctx, func(ctx context.Context) {
		if file, ok := inTurn(ctx, picture); ok {
			address.Set(stopgap.PreviewPicture(ctx, file.MIME, file.Data))
		}
	})
	return h.IfElse(func(t *rx.Track) bool { return !address.Get(t).IsZero() }, func(context.Context) h.Node {
		return h.Img(rowPictureImage.Sheet(), h.SrcPreview(address.Peek()), h.Attr("alt", ""), h.OnError(func(h.Event) { address.Set(h.PreviewURL{}) }))
	}, icon)
}

// inTurn reads the file when it is its turn. A row that has gone meanwhile reads nothing.
func inTurn(ctx context.Context, picture RowPicture) (PickedFile, bool) {
	select {
	case pictureTurns <- struct{}{}:
	case <-ctx.Done():
		return PickedFile{}, false
	}
	defer func() { <-pictureTurns }()
	file, err := picture.Load(ctx, picture.ID)
	return file, err == nil && ctx.Err() == nil
}
