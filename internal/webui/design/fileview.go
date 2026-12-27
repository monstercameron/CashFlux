// SPDX-License-Identifier: MIT

package design

import (
	"context"
	"strings"

	"github.com/monstercameron/GoWebFrameWerks/app"
	"github.com/monstercameron/GoWebFrameWerks/css"
	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/rx"
	"github.com/monstercameron/GoWebFrameWerks/web/device"

	"github.com/monstercameron/GoWebFrameWidgets/ds"
	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel/artifacts"
	"github.com/monstercameron/CashFlux/internal/stopgap"
)

// PickedFile is a file with its contents: one a person chose, or one to show or download.
type PickedFile struct {
	Name, MIME string
	Data       []byte
}

// FileViewOpts parameterises FileView.
type FileViewOpts struct {
	ID string
	// Name is what the picture shows, for people who cannot see it.
	Name kit.Text
	// Load reads the file. It runs once, when the view is drawn, and again for "Try again".
	Load func(ctx context.Context, id string) (PickedFile, error)
}

type fileState int

const (
	fileLoading fileState = iota
	fileFailed
	fileHidden // it is there, and the browser cannot draw it
	fileShown
)

var (
	fileFrameStyle = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("display: grid; place-items: center; inline-size: 100%; aspect-ratio: 4 / 3; overflow: hidden; border: var(--fw-line-subtle); border-radius: var(--fw-radius-md); background: var(--fw-surface)"))
	}}
	fileSkeletonStyle = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("inline-size: 100%; padding: var(--fw-space-md); box-sizing: border-box"))
	}}
	fileTriggerStyle = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("display: flex; align-items: center; justify-content: center; inline-size: 100%; block-size: 100%"))
	}}
	pictureStyle = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("display: block; max-inline-size: 100%; max-block-size: 100%; inline-size: auto; block-size: auto; object-fit: contain"))
	}}
)

// FileView shows a picture the app keeps itself, as wide as its place, and in full on the whole screen
// when it is pressed. It says so when the file cannot be read, and when the browser cannot draw it: a
// contract as PDF, or a photo in a format of its own.
func FileView(ctx context.Context, o FileViewOpts) h.Node {
	state, problem, picture := rx.New(fileLoading), rx.New(error(nil)), rx.New(h.PreviewURL{})
	var full PickedFile
	load := func() {
		state.Set(fileLoading)
		app.Go(ctx, func(ctx context.Context) {
			file, err := o.Load(ctx, o.ID)
			if ctx.Err() != nil {
				return
			}
			if err != nil {
				problem.Set(err)
				state.Set(fileFailed)
				return
			}
			preview := stopgap.PreviewPicture(ctx, file.MIME, file.Data)
			if preview.IsZero() {
				state.Set(fileHidden)
				return
			}
			full = file
			picture.Set(preview)
			state.Set(fileShown)
		})
	}
	stopgap.AfterFirstPaint(ctx, load)
	return h.Key(state.Get, func(ctx context.Context, now fileState) h.Node {
		switch now {
		case fileFailed:
			return loadFailed(ctx, problem.Peek(), load)
		case fileHidden:
			return h.P(noteStyle.Sheet(), kit.Msg("web.file.hidden").Node(ctx))
		case fileShown:
			// The viewer makes an address of its own, which lasts as long as it is open.
			viewer := widgets.NewLightbox(ctx, widgets.LightboxOpts{Common: kit.Common{ID: "full-" + o.ID}, Images: []widgets.LightboxImage{{
				Alt: firstOf(o.Name, kit.Msg("web.file.open")), Load: func(ctx context.Context) (h.PreviewURL, error) {
					return stopgap.PreviewPicture(ctx, full.MIME, full.Data), nil
				},
			}}})
			return h.Fragment(
				h.Div(fileFrameStyle.Sheet(), fileTrigger(ctx, viewer, o.Name, picture.Peek(), func(h.Event) { state.Set(fileHidden) })),
				viewer.Node(ctx),
			)
		}
		return h.Div(fileFrameStyle.Sheet(), h.Div(fileSkeletonStyle.Sheet(), widgets.Skeleton(ctx, widgets.SkeletonOpts{Lines: 6})))
	})
}

func fileTrigger(ctx context.Context, viewer *widgets.Lightbox, name kit.Text, picture h.PreviewURL, onError func(h.Event)) h.Node {
	language := i18n.Locale(ctx)
	open := func(t *rx.Track) string {
		language(t)
		if label := strings.TrimSpace(name.Getter(ctx)(t)); label != "" {
			return i18n.T(ctx, "web.file.open.named", i18n.Str("name", label))
		}
		return i18n.T(ctx, "web.file.open")
	}
	return viewer.Trigger(0,
		fileTriggerStyle.Sheet(),
		h.BindAttr("aria-label", open),
		h.Img(pictureStyle.Sheet(), h.SrcPreview(picture), h.Alt(""), h.OnError(onError)),
	)
}

// DownloadFile hands a file to the browser, which puts it where downloads go. Active or unknown types
// go as application/octet-stream so a browser that opens files instead of saving them cannot run scripts.
func DownloadFile(ctx context.Context, file PickedFile) error {
	mime, _ := artifacts.SafeMIME(file.MIME, file.Data)
	return device.DownloadBlob(ctx, file.Name, mime, file.Data)
}

// Print opens the browser's print window, once everything that changed is on the page, and returns
// when it has closed. GlobalCSS leaves out on paper what is only for the screen. It blocks, so call
// it in app.Go and not in an event handler. Off the browser it returns device.ErrUnavailable.
func Print(ctx context.Context) error { return stopgap.Print(ctx) }
