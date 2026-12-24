// SPDX-License-Identifier: MIT

package docfile

import (
	"net/http"
	"slices"
)

// PictureTypes are the pictures that every browser the app runs in can draw. A drawing (SVG) is none of
// them: it can hold a script.
var PictureTypes = []string{"image/png", "image/jpeg", "image/gif", "image/webp", "image/avif"}

// Picture returns which of PictureTypes a file is by its first bytes, whatever its name or the browser
// says, or "" for anything else.
func Picture(data []byte) string {
	if len(data) >= 12 && string(data[4:8]) == "ftyp" && (string(data[8:12]) == "avif" || string(data[8:12]) == "avis") {
		return "image/avif"
	}
	if kind := http.DetectContentType(data); slices.Contains(PictureTypes, kind) {
		return kind
	}
	return ""
}
