// SPDX-License-Identifier: MIT

package stopgap

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"slices"

	"github.com/monstercameron/CashFlux/internal/docfile"
)

// Why SmallerPicture has nothing to return.
var (
	// ErrPicture means that it is no picture, or one that this browser cannot draw.
	ErrPicture = errors.New("stopgap: not a picture that can be drawn")
	// ErrPictureTooLarge means more than MaxPicture.
	ErrPictureTooLarge = errors.New("stopgap: the picture is too large")
)

// MaxPicture is the size of the largest file SmallerPicture reads, in bytes.
const MaxPicture = 25 * docfile.MB

// SmallerPicture returns a picture as a JPEG whose longer side has at most longest pixels, the right way
// up. One that is small already keeps its measures. White stands behind see-through parts, and of
// a moving picture the first one is left. The result is always encoded anew, so nothing else that was
// in the file is in it, such as the place where a photo was taken.
//
// What a file is goes by its first bytes and never by its name. It blocks, so call it in app.Go or in
// a command. When ctx ends, it returns at once with the error of ctx.
//
// Off the browser there is nothing that draws, so the bytes come back unchanged after the same checks.
// That is for tests only.
//
// Replaced by device.ResizeImage: https://github.com/monstercameron/GoWebFrameWerks/issues/243
func SmallerPicture(ctx context.Context, data []byte, longest int) ([]byte, error) {
	if len(data) > MaxPicture {
		return nil, ErrPictureTooLarge
	}
	kind := pictureKind(data)
	if kind == "" || longest < 1 {
		return nil, ErrPicture
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return smaller(ctx, kind, data, longest)
}

// photoBrands are the kinds of ISO media files that hold a photo and not a film.
var photoBrands = map[string]string{
	"heic": "image/heic", "heix": "image/heic", "heim": "image/heic", "heis": "image/heic", "mif1": "image/heif", "msf1": "image/heif",
	"avif": "image/avif", "avis": "image/avif",
}

// pictureKind returns the type of a picture by its first bytes, or nothing. SVG is none, because it
// can hold more than a picture.
func pictureKind(data []byte) string {
	starts := func(with string) bool { return bytes.HasPrefix(data, []byte(with)) }
	switch {
	case starts("\xff\xd8\xff"):
		return "image/jpeg"
	case starts("\x89PNG\r\n\x1a\n"):
		return "image/png"
	case starts("GIF87a"), starts("GIF89a"):
		return "image/gif"
	case len(data) < 12:
		return ""
	case starts("RIFF") && string(data[8:12]) == "WEBP":
		return "image/webp"
	case string(data[4:8]) == "ftyp":
		return photoBrands[string(data[8:12])]
	}
	return ""
}

// measures returns the width and height in the header of a JPEG or a PNG, as they are stored, and zero
// when they are not found. Photos of a phone are among these, and only for them is it worth it.
func measures(data []byte) (width, height int) {
	switch pictureKind(data) {
	case "image/png":
		if len(data) >= 24 {
			return int(binary.BigEndian.Uint32(data[16:])), int(binary.BigEndian.Uint32(data[20:]))
		}
	case "image/jpeg":
		return jpegMeasures(data)
	}
	return 0, 0
}

// jpegMeasures walks from segment to segment until the one that begins a frame.
func jpegMeasures(data []byte) (width, height int) {
	notFrames := []byte{0xc4, 0xc8, 0xcc} // tables, which stand between the markers of frames
	for at := 2; at+9 <= len(data) && data[at] == 0xff; {
		marker := data[at+1]
		if marker == 0xff { // filling
			at++
			continue
		}
		if marker >= 0xc0 && marker <= 0xcf && !slices.Contains(notFrames, marker) {
			return int(binary.BigEndian.Uint16(data[at+7:])), int(binary.BigEndian.Uint16(data[at+5:]))
		}
		at += 2 + int(binary.BigEndian.Uint16(data[at+2:]))
	}
	return 0, 0
}

// fitted returns measures in the same proportion whose longer side is at most longest.
func fitted(width, height, longest int) (int, int) {
	long := max(width, height)
	if long <= longest {
		return width, height
	}
	scaled := func(side int) int { return max(1, (side*longest+long/2)/long) }
	return scaled(width), scaled(height)
}
