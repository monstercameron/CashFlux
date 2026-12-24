// SPDX-License-Identifier: MIT

package stopgap

import (
	"context"
	"mime"
	"slices"

	"github.com/monstercameron/GoWebFrameWerks/h"

	"github.com/monstercameron/CashFlux/internal/docfile"
)

// drawn are the pictures browsers draw and never run.
var drawn = []string{"image/png", "image/jpeg", "image/gif", "image/webp", "image/avif"}

// PreviewPicture returns an address under which the page can show a picture it holds itself, for
// h.SrcPreview. It lasts as long as the part of the page ctx belongs to. It is zero for anything but
// a picture, and off the browser.
//
// An SVG drawing of an earlier version is shown inside a frame, see docfile.Framed: the address is one of
// the app, and a person who opens it by itself would otherwise run what is in the drawing.
//
// Replaced by device.PreviewBytes: https://github.com/monstercameron/GoWebFrameWerks/issues/218
func PreviewPicture(ctx context.Context, mimeType string, data []byte) h.PreviewURL {
	picture := picture(mimeType, data)
	if len(picture.data) == 0 {
		return h.PreviewURL{}
	}
	return h.NewPreviewURL(ctx, picture)
}

// picture returns what the address leads to. It is empty when there is nothing a browser may draw.
func picture(mimeType string, data []byte) blob {
	kind, _, err := mime.ParseMediaType(mimeType)
	switch {
	case err != nil:
		return blob{}
	case kind == docfile.SVG:
		return blob{kind: kind, data: docfile.Framed(data)}
	case slices.Contains(drawn, kind):
		return blob{kind: kind, data: data}
	}
	return blob{}
}

// blob is what h.NewPreviewURL makes an address for.
type blob struct {
	kind string
	data []byte
}
