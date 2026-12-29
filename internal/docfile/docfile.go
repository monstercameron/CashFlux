// SPDX-License-Identifier: MIT

// Package docfile decides which files a person may attach. A stored file is opened on the app's own
// origin, so anything a browser would run as a page or a script is refused.
package docfile

import (
	"bytes"
	"errors"
	"fmt"
	"mime"
	"net/http"
	"path/filepath"
	"slices"
	"strings"

	"github.com/monstercameron/CashFlux/internal/artifacts"
)

// Sizes are counted in thousands everywhere: a MB is 1,000,000 bytes (#741).
const (
	MB = 1_000_000
	// MaxBytes is the size of the largest file that can be attached.
	MaxBytes = 20 * MB
	// MaxAgain is the size of the largest file that an earlier version took, 23 times 1024 times 1024
	// bytes. Such files stay, and can be chosen again when their contents are lost.
	MaxAgain = 23 << 20
)

// The reasons a file is refused.
var (
	ErrEmpty       = errors.New("docfile: the file is empty")
	ErrTooLarge    = errors.New("docfile: the file is too large")
	ErrUnnamed     = errors.New("docfile: the file has no name")
	ErrUnsupported = errors.New("docfile: this type of file is not allowed")
)

// File is what is stored about an accepted file.
type File struct {
	// MIME is the media type in lower case, without parameters. It is empty when none was declared.
	MIME string
	// Kind is one of the kinds of internal/artifacts.
	Kind string
}

// Check judges a file by its size, its name, the media type the browser declared for it and its
// first bytes.
func Check(name, declared string, data []byte) (File, error) {
	return check(name, declared, data, MaxBytes)
}

// CheckAgain is Check for a file that takes the place of one that was kept before.
func CheckAgain(name, declared string, data []byte) (File, error) {
	return check(name, declared, data, MaxAgain)
}

func check(name, declared string, data []byte, largest int) (File, error) {
	switch {
	case len(data) == 0:
		return File{}, ErrEmpty
	case len(data) > largest:
		return File{}, ErrTooLarge
	case strings.TrimSpace(name) == "":
		return File{}, ErrUnnamed
	}
	file, err := fromType(declared, data)
	if err != nil {
		return File{}, err
	}
	if err := checkName(name, data); err != nil {
		return File{}, err
	}
	if markup(data) {
		return File{}, fmt.Errorf("%w: the contents are markup", ErrUnsupported)
	}
	return file, nil
}

// fromType reads the declared media type. A file whose kind has a known signature (PDF, PNG,
// JPEG, WebP) must begin with it, and any image must be one a browser only draws.
func fromType(declared string, data []byte) (File, error) {
	declared = strings.TrimSpace(declared)
	if declared == "" {
		return File{Kind: artifacts.KindDocument}, nil
	}
	mediaType, _, err := mime.ParseMediaType(declared)
	if err != nil {
		return File{}, fmt.Errorf("%w: %q", ErrUnsupported, declared)
	}
	mediaType = strings.ToLower(mediaType)
	top, sub, _ := strings.Cut(mediaType, "/")
	if scriptCapableSubtype(sub) {
		return File{}, fmt.Errorf("%w: %s", ErrUnsupported, mediaType)
	}
	if top != "image" {
		if !matchesSignature(mediaType, data) {
			return File{}, fmt.Errorf("%w: not a %s file", ErrUnsupported, mediaType)
		}
		return File{MIME: mediaType, Kind: artifacts.KindDocument}, nil
	}
	if !imageSubtypes[strings.TrimPrefix(sub, "x-")] || !looksLikeRaster(data) || !matchesSignature(mediaType, data) {
		return File{}, fmt.Errorf("%w: not a %s image", ErrUnsupported, mediaType)
	}
	return File{MIME: mediaType, Kind: artifacts.KindImage}, nil
}

func checkName(name string, data []byte) error {
	name = strings.TrimRight(strings.TrimSpace(name), ". ")
	if strings.HasSuffix(name, "/") || strings.HasSuffix(name, `\`) {
		return fmt.Errorf("%w: the name ends in a path separator", ErrUnsupported)
	}
	ext := strings.ToLower(filepath.Ext(name))
	if refusedExtensions[ext] {
		return fmt.Errorf("%w: %s files", ErrUnsupported, ext)
	}
	if kind, ok := signatureExtensions[ext]; ok && !matchesSignature(kind, data) {
		return fmt.Errorf("%w: not a %s file", ErrUnsupported, kind)
	}
	return nil
}

// markup reports whether the contents are a page, a script or a drawing that can hold one,
// whatever the file claims to be.
func markup(data []byte) bool {
	if text, ok := sniffText(data); ok {
		if slices.ContainsFunc(leadingMarkup, func(m string) bool { return strings.HasPrefix(text, m) }) ||
			slices.ContainsFunc(embeddedMarkup, func(m string) bool { return strings.Contains(text, m) }) {
			return true
		}
	}
	sniffed := http.DetectContentType(data[:min(len(data), 512)])
	return strings.HasPrefix(sniffed, "text/html") || strings.HasPrefix(sniffed, "text/xml")
}

// scriptCapableSubtype reports whether a media subtype is markup or script that a browser would
// run: HTML, XML and its +xml/+html derivatives (SVG, XHTML, XSLT), XSL, and JavaScript.
// Office formats such as the vnd.openxmlformats types are not markup and pass.
func scriptCapableSubtype(sub string) bool {
	switch sub {
	case "html", "xml", "xsl", "xslt", "svg":
		return true
	}
	return strings.HasSuffix(sub, "+xml") || strings.HasSuffix(sub, "+html") ||
		strings.Contains(sub, "javascript") || strings.Contains(sub, "ecmascript")
}

// refusedExtensions are file extensions of script-capable formats.
var refusedExtensions = map[string]bool{
	".svg": true, ".svgz": true, ".html": true, ".htm": true, ".xhtml": true, ".xhtm": true, ".xht": true,
	".shtml": true, ".shtm": true, ".mht": true, ".mhtml": true,
	".xml": true, ".xsl": true, ".xslt": true, ".js": true, ".mjs": true, ".hta": true,
}

// safeDownloadTypes are the non-executable media types that a browser download may keep.
// Everything else (including SVG, HTML, XHTML, XML, JavaScript, unknown, empty, and bytes
// that look like markup) becomes application/octet-stream so opening a blob URL never runs
// scripts on the app origin.
var safeDownloadTypes = map[string]bool{
	"application/json":         true,
	"application/octet-stream": true,
	"application/pdf":          true,
	"application/vnd.sqlite3":  true,
	"image/avif":               true,
	"image/bmp":                true,
	"image/gif":                true,
	"image/heic":               true,
	"image/heif":               true,
	"image/jpeg":               true,
	"image/png":                true,
	"image/tiff":               true,
	"image/webp":               true,
	"text/csv":                 true,
	"text/markdown":            true,
	"text/plain":               true,
}

// safeInlineTypes are the subset of safeDownloadTypes that a browser may render inline
// in a new tab. Anything else must be downloaded as an attachment.
var safeInlineTypes = map[string]bool{
	"application/pdf": true,
	"image/gif":       true,
	"image/jpeg":      true,
	"image/png":       true,
	"image/webp":      true,
}

// SafeMIME returns the non-executable media type a file may be opened or downloaded with,
// and whether a browser may render it inline in a tab. Any non-allowlisted or script-capable
// type, markup content, or image that fails raster magic-byte inspection is forced to
// application/octet-stream with inline=false.
func SafeMIME(declared string, data []byte) (safe string, inline bool) {
	mediaType, _, err := mime.ParseMediaType(strings.TrimSpace(declared))
	if err != nil {
		return "application/octet-stream", false
	}
	mediaType = strings.ToLower(mediaType)
	top, sub, _ := strings.Cut(mediaType, "/")
	if scriptCapableSubtype(sub) || !safeDownloadTypes[mediaType] || markup(data) {
		return "application/octet-stream", false
	}
	if (top == "image" && !looksLikeRaster(data)) || !matchesSignature(mediaType, data) {
		return "application/octet-stream", false
	}
	return mediaType, safeInlineTypes[mediaType]
}

// signatureExtensions maps extensions whose contents must begin with that format's magic bytes.
var signatureExtensions = map[string]string{
	".pdf":  "application/pdf",
	".png":  "image/png",
	".jpg":  "image/jpeg",
	".jpeg": "image/jpeg",
	".webp": "image/webp",
}

// pdfHeaderWindow is how far into a PDF file the %PDF- header may appear (ISO 32000-1 / PDF 1.7
// Appendix H §3.4.1): scanners, printers and bank portals often prepend a BOM, whitespace or PJL
// header before %PDF-.
const pdfHeaderWindow = 1024

// matchesSignature reports whether data has the magic bytes of mediaType for the formats with a
// required signature (PDF, PNG, JPEG, WebP). Other media types return true.
func matchesSignature(mediaType string, data []byte) bool {
	switch mediaType {
	case "application/pdf":
		return bytes.Contains(data[:min(len(data), pdfHeaderWindow)], []byte("%PDF-"))
	case "image/png", "image/x-png":
		return bytes.HasPrefix(data, []byte("\x89PNG\r\n\x1a\n"))
	case "image/jpeg", "image/jpg":
		return bytes.HasPrefix(data, []byte{0xFF, 0xD8, 0xFF})
	case "image/webp":
		return len(data) >= 12 && string(data[:4]) == "RIFF" && string(data[8:12]) == "WEBP"
	default:
		return true
	}
}

// imageSubtypes are the raster image subtypes filed as images.
var imageSubtypes = map[string]bool{
	"png": true, "jpeg": true, "jpg": true, "gif": true, "webp": true, "heic": true,
	"heif": true, "avif": true, "bmp": true, "tiff": true,
}

// leadingMarkup are the beginnings that make a file script-capable whatever it claims.
var leadingMarkup = []string{"<svg", "<script", "<html", "<!doctype", "<?xml", "<iframe", "<body", "<head"}

// embeddedMarkup are markup forms that make a text file script-capable wherever they appear in
// its first sniffBytes bytes.
var embeddedMarkup = []string{"<svg", "<script", "<html", "<!doctype html", "<iframe"}

// sniffBytes is how much of a file is read for markup.
const sniffBytes = 64 << 10

// sniffText returns the lower-cased leading text of data for markup checks: a UTF-8 or UTF-16
// byte-order mark is removed (UTF-16 is reduced to its ASCII characters), then leading space. The
// bool is false when the bytes are binary.
func sniffText(data []byte) (string, bool) {
	if len(data) > sniffBytes {
		data = data[:sniffBytes]
	}
	switch {
	case len(data) >= 2 && data[0] == 0xFF && data[1] == 0xFE:
		data = utf16ASCII(data[2:], 1)
	case len(data) >= 2 && data[0] == 0xFE && data[1] == 0xFF:
		data = utf16ASCII(data[2:], 0)
	default:
		data = []byte(strings.TrimPrefix(string(data), "\xef\xbb\xbf"))
	}
	if slices.Contains(data[:min(len(data), 512)], 0) {
		return "", false
	}
	return strings.ToLower(strings.TrimLeft(string(data), " \t\r\n\f\v")), true
}

// utf16ASCII keeps the low byte of each UTF-16 code unit whose other byte is zero, which is enough
// to read ASCII markup; the high byte sits at offset hi of each pair.
func utf16ASCII(data []byte, hi int) []byte {
	out := make([]byte, 0, len(data)/2)
	for i := 0; i+1 < len(data); i += 2 {
		if data[i+hi] == 0 {
			out = append(out, data[i+1-hi])
		} else {
			out = append(out, '?')
		}
	}
	return out
}

// looksLikeRaster reports whether data starts with the magic bytes of a raster image format: PNG,
// JPEG, GIF, WebP, BMP, TIFF, or the HEIF family.
func looksLikeRaster(data []byte) bool {
	switch {
	case bytes.HasPrefix(data, []byte("\x89PNG\r\n\x1a\n")),
		bytes.HasPrefix(data, []byte{0xFF, 0xD8, 0xFF}),
		bytes.HasPrefix(data, []byte("GIF87a")), bytes.HasPrefix(data, []byte("GIF89a")),
		bytes.HasPrefix(data, []byte("BM")),
		bytes.HasPrefix(data, []byte("II*\x00")), bytes.HasPrefix(data, []byte("MM\x00*")):
		return true
	case len(data) >= 12 && string(data[:4]) == "RIFF" && string(data[8:12]) == "WEBP":
		return true
	case len(data) >= 12 && string(data[4:8]) == "ftyp":
		return true
	}
	return false
}
