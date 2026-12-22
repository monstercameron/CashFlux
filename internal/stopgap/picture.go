// SPDX-License-Identifier: MIT

package stopgap

import (
	"context"
	"mime"
	"slices"

	"github.com/monstercameron/GoWebFrameWerks/h"
)

// drawn are the pictures browsers draw and never run.
var drawn = []string{"image/png", "image/jpeg", "image/gif", "image/webp", "image/avif"}

// PreviewPicture returns an address under which the page can show a picture it holds itself, for
// h.SrcPreview. It lasts as long as the part of the page ctx belongs to. It is zero for anything but
// a picture, and off the browser.
//
// Replaced by device.PreviewBytes: https://github.com/monstercameron/GoWebFrameWerks/issues/218
func PreviewPicture(ctx context.Context, mimeType string, data []byte) h.PreviewURL {
	kind, _, err := mime.ParseMediaType(mimeType)
	if err != nil || !slices.Contains(drawn, kind) || len(data) == 0 {
		return h.PreviewURL{}
	}
	return h.NewPreviewURL(ctx, blob{kind: kind, data: data})
}

// blob is what h.NewPreviewURL makes an address for.
type blob struct {
	kind string
	data []byte
}
