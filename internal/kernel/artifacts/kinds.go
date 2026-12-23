// SPDX-License-Identifier: MIT

package artifacts

import (
	"bytes"
	"cmp"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"path"
	"strings"

	"github.com/monstercameron/CashFlux/internal/artifacts"
	"github.com/monstercameron/CashFlux/internal/docfile"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
)

const plainData = "application/octet-stream"

// endings are the endings of the types that files are kept with.
var endings = map[string]string{
	"image/png": ".png", "image/jpeg": ".jpg", "image/jpg": ".jpg", "image/gif": ".gif", "image/webp": ".webp", "image/heic": ".heic",
	"image/heif": ".heif", "image/avif": ".avif", "image/bmp": ".bmp", "image/tiff": ".tiff", docfile.SVG: ".svg", "application/pdf": ".pdf",
	"text/csv": ".csv", "text/tab-separated-values": ".tsv", "text/plain": ".txt", "application/json": ".json",
}

var kindEndings = map[Kind]string{Picture: ".jpg", PDF: ".pdf", Sheet: ".csv", Other: ".bin"}

// ending returns the ending of a name in small letters, or "" when what follows the last dot is none.
func ending(name string) string {
	ext := strings.ToLower(path.Ext(strings.TrimSpace(name)))
	if len(ext) < 2 || len(ext) > 6 || strings.ContainsAny(ext, " ,;()") {
		return ""
	}
	return ext
}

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
	name := ending(cmp.Or(file.File, file.Name))
	switch {
	case file.MIME == "application/pdf" || file.MIME == "" && name == ".pdf":
		return PDF
	case strings.HasPrefix(file.MIME, "image/"):
		return Picture
	}
	return Other
}

func mimeOf(file domain.Artifact) string {
	name := ending(fileName(file))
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
	if ending(name) != "" {
		return name
	}
	return cmp.Or(name, "file") + cmp.Or(endings[file.MIME], kindEndings[kindOf(file)])
}

// judged is an upload that may be kept, as its record says it.
func judged(upload Upload) (domain.Artifact, error) {
	checked, err := docfile.Check(upload.Name, upload.MIME, upload.Data)
	switch {
	case errors.Is(err, docfile.ErrEmpty):
		return domain.Artifact{}, refuse("file", ProblemEmpty)
	case errors.Is(err, docfile.ErrTooLarge):
		return domain.Artifact{}, refuse("file", ProblemTooLarge, MaxBytes>>20)
	case errors.Is(err, docfile.ErrUnnamed):
		return domain.Artifact{}, refuse("file", ProblemUnnamed)
	case err != nil:
		return domain.Artifact{}, refuse("file", ProblemType)
	}
	sum := sha256.Sum256(upload.Data)
	name := strings.TrimSpace(upload.Name)
	out := domain.Artifact{
		Kind: checked.Kind, MIME: checked.MIME, Size: len(upload.Data), File: name, Digest: hex.EncodeToString(sum[:]),
		Name: name,
	}
	if ending(name) != "" {
		out.Name = cmp.Or(strings.TrimSpace(strings.TrimSuffix(name, path.Ext(name))), name)
	}
	switch {
	case checked.Kind == artifacts.KindImage:
	case bytes.HasPrefix(upload.Data, []byte("%PDF-")):
		out.Kind, out.MIME = artifacts.KindPDF, "application/pdf"
	case isTable(name, checked.MIME):
		// One that cannot be read as a table is kept all the same, as a paper.
		if columns, rows, err := artifacts.ParseCSV(upload.Data); err == nil {
			out.Kind, out.Columns, out.Rows = artifacts.KindCSV, columns, rows
		}
	}
	return out, nil
}

func isTable(name, mime string) bool {
	switch ending(name) {
	case ".csv", ".tsv":
		return true
	}
	return mime == "text/csv" || mime == "text/tab-separated-values"
}

// notKept says why contents could not be kept.
func notKept(err error) error {
	var full *kernel.NoRoomError
	switch {
	case errors.As(err, &full) && full.Missing > 0:
		return refuse("file", ProblemNoRoomFor, (full.Missing+1<<20-1)>>20)
	case errors.Is(err, kernel.ErrNoRoom):
		return refuse("file", ProblemNoRoom)
	}
	return err
}
