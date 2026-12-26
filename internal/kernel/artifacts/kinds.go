// SPDX-License-Identifier: MIT

package artifacts

import (
	"cmp"
	"errors"
	"strings"

	"github.com/monstercameron/CashFlux/internal/artifacts"
	"github.com/monstercameron/CashFlux/internal/docfile"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
)

const (
	plainData      = "application/octet-stream"
	problemPicture = "artifacts.problem.picture"
)

// endings are the endings of the types that files are kept with.
var endings = map[string]string{
	"image/png": ".png", "image/jpeg": ".jpg", "image/jpg": ".jpg", "image/gif": ".gif", "image/webp": ".webp", "image/heic": ".heic",
	"image/heif": ".heif", "image/avif": ".avif", "image/bmp": ".bmp", "image/tiff": ".tiff", docfile.SVG: ".svg", "application/pdf": ".pdf",
	"text/csv": ".csv", "text/tab-separated-values": ".tsv", "text/plain": ".txt", "application/json": ".json",
}

var kindEndings = map[Kind]string{Picture: ".jpg", PDF: ".pdf", Sheet: ".csv", Other: ".bin"}

// kindOf says what sort of file a record is about.
func kindOf(file domain.Artifact) Kind {
	switch file.Kind {
	case artifacts.KindImage:
		return Picture
	case artifacts.KindPDF:
		return PDF
	case artifacts.KindCSV, artifacts.KindJSON:
		return Sheet
	}
	// Papers of accounts had no kind of their own before.
	name := docfile.Ending(cmp.Or(file.File, file.Name))
	switch {
	case file.MIME == "application/pdf" || file.MIME == "" && name == ".pdf":
		return PDF
	case strings.HasPrefix(file.MIME, "image/"):
		return Picture
	}
	return Other
}

func mimeOf(file domain.Artifact) string {
	name := docfile.Ending(fileName(file))
	for mime, ending := range endings {
		if ending == name && mime != "image/jpg" {
			return mime
		}
	}
	return plainData
}

// fileName is the name for downloading. Files of older versions have only the name a person sees.
func fileName(file domain.Artifact) string {
	name := strings.TrimSpace(cmp.Or(file.File, file.Name))
	if docfile.Ending(name) != "" {
		return name
	}
	return cmp.Or(name, "file") + cmp.Or(endings[file.MIME], kindEndings[kindOf(file)])
}

// judged is an upload that may be kept, as its record says it. One that is chosen again may be as large
// as earlier versions took it.
func judged(upload Upload, again bool) (domain.Artifact, error) {
	read, largest := docfile.Record, MaxBytes
	if again {
		read, largest = docfile.RecordAgain, MaxAgain
	}
	record, err := read(upload.Name, upload.MIME, upload.Data)
	switch {
	case errors.Is(err, docfile.ErrEmpty):
		return record, refuse("file", ProblemEmpty)
	case errors.Is(err, docfile.ErrTooLarge):
		return record, refuse("file", ProblemTooLarge, largest/docfile.MB)
	case errors.Is(err, docfile.ErrUnnamed):
		return record, refuse("file", ProblemUnnamed)
	case err != nil:
		if isUnreadablePicture(upload, err) {
			return record, refuse("file", problemPicture)
		}
		return record, refuse("file", ProblemType)
	}
	return record, nil
}

// isUnreadablePicture reports whether upload failed because a raster picture file is damaged or
// cannot be read rather than because it is a script-capable or markup file such as HTML or SVG.
func isUnreadablePicture(upload Upload, err error) bool {
	if !errors.Is(err, docfile.ErrUnsupported) || !strings.Contains(err.Error(), "not a ") {
		return false
	}
	switch docfile.Ending(upload.Name) {
	case ".png", ".jpg", ".jpeg", ".webp", ".gif":
	default:
		if !strings.HasPrefix(strings.ToLower(strings.TrimSpace(upload.MIME)), "image/") {
			return false
		}
	}
	head := strings.ToLower(string(upload.Data[:min(len(upload.Data), 512)]))
	for _, mark := range []string{"<svg", "<script", "<html", "<!doctype", "<?xml"} {
		if strings.Contains(head, mark) {
			return false
		}
	}
	return true
}

// SafeMIME returns the non-executable media type a file may be opened or downloaded with, and whether
// a browser may render it inline in a tab.
func SafeMIME(declared string, data []byte) (safe string, inline bool) {
	return docfile.SafeMIME(declared, data)
}

// notKept says why contents could not be kept.
func notKept(err error) error {
	var full *kernel.NoRoomError
	switch {
	case errors.As(err, &full) && full.Missing > 0:
		return refuse("file", ProblemNoRoomFor, (full.Missing+docfile.MB-1)/docfile.MB)
	case errors.Is(err, kernel.ErrNoRoom):
		return refuse("file", ProblemNoRoom)
	}
	return err
}
