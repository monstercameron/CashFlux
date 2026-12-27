// SPDX-License-Identifier: MIT

// Package artifacts is the pure logic for user-stored assets (uploaded images and
// imported CSV/JSON datasets): the kinds, reading a table into columns + rows,
// building a data URL for an image, byte-size accounting, and validation. It has
// no platform dependencies, so it unit-tests on native Go; the wasm UI handles
// the file picker and persistence.
package artifacts

import (
	"bytes"
	"encoding/base64"
	"encoding/csv"
	"fmt"
	"strings"

	"github.com/monstercameron/CashFlux/internal/csvsafe"
	"github.com/monstercameron/CashFlux/internal/domain"
)

// Artifact kinds, stored in domain.Artifact.Kind.
const (
	KindImage = "image"
	KindCSV   = "csv"
	KindJSON  = "json"
	KindPDF   = "pdf"
	// KindDocument is an attached account document (statement, contract, title) that is not an image.
	KindDocument = "document"
)

// IsBinaryKind reports whether an artifact kind stores raw file Bytes (and is
// therefore blob-backed: its bytes live in IndexedDB, not the SQLite dataset).
// Images, PDFs and account documents are binary; CSV/JSON are held as parsed columns/rows.
func IsBinaryKind(kind string) bool {
	return kind == KindImage || kind == KindPDF || kind == KindDocument
}

// KeepsFile reports whether the contents of a file are kept outside its record: those of a picture, a PDF
// or a paper always, those of a table when it was added by a version that keeps the original.
func KeepsFile(a domain.Artifact) bool { return IsBinaryKind(a.Kind) || a.Digest != "" }

// Carries reports whether a record holds contents that belong outside it. A backup has them in there, so
// they are there after a restore until device.MoveFiles has moved them.
func Carries(a domain.Artifact) bool { return KeepsFile(a) && len(a.Bytes) > 0 }

// Light returns a record without the contents that it carries. It says how large they are.
func Light(a domain.Artifact) domain.Artifact {
	if Carries(a) {
		a.Size, a.Bytes = len(a.Bytes), nil
	}
	return a
}

// DataURL builds a `data:` URL for raw bytes with the given MIME type, suitable
// for an <img src>. An empty MIME defaults to application/octet-stream.
func DataURL(mime string, data []byte) string {
	if mime == "" {
		mime = "application/octet-stream"
	}
	return "data:" + mime + ";base64," + base64.StdEncoding.EncodeToString(data)
}

// Size reports the storage footprint of an artifact in bytes: the raw bytes plus
// the length of the parsed cells (an estimate good enough for a storage meter).
func Size(a domain.Artifact) int {
	n := len(a.Bytes)
	for _, c := range a.Columns {
		n += len(c)
	}
	for _, row := range a.Rows {
		for _, cell := range row {
			n += len(cell)
		}
	}
	return n
}

// HumanSize renders a byte count as a compact human string (B, KB, MB).
func HumanSize(n int) string {
	return HumanSize64(int64(n))
}

// HumanSize64 renders an int64 byte count without narrowing on wasm32.
func HumanSize64(n int64) string {
	switch {
	case n >= 1<<20:
		return fmt.Sprintf("%.1f MB", float64(n)/(1<<20))
	case n >= 1<<10:
		return fmt.Sprintf("%.1f KB", float64(n)/(1<<10))
	default:
		return fmt.Sprintf("%d B", n)
	}
}

// Validate reports human-readable problems with an artifact, or nil if valid: it
// needs an ID, a name, a known kind, and content appropriate to that kind.
func Validate(a domain.Artifact) []string {
	var errs []string
	if a.ID == "" {
		errs = append(errs, "An artifact needs an id.")
	}
	if strings.TrimSpace(a.Name) == "" {
		errs = append(errs, "An artifact needs a name.")
	}
	switch a.Kind {
	case KindImage:
		if len(a.Bytes) == 0 {
			errs = append(errs, "An image artifact needs image data.")
		}
	case KindPDF:
		if len(a.Bytes) == 0 {
			errs = append(errs, "A PDF artifact needs file data.")
		}
	case KindDocument:
		if len(a.Bytes) == 0 {
			errs = append(errs, "A document artifact needs file data.")
		}
	case KindCSV, KindJSON:
		if len(a.Columns) == 0 && len(a.Rows) == 0 && len(a.Bytes) == 0 {
			errs = append(errs, "A dataset artifact needs data.")
		}
	default:
		errs = append(errs, "Unknown artifact kind.")
	}
	return errs
}

// CSVBytes writes a table whose original file was not kept. A spreadsheet shows every cell and runs none of
// them as a formula.
func CSVBytes(columns []string, rows [][]string) []byte {
	var buf bytes.Buffer
	w := csv.NewWriter(&buf)
	if len(columns) > 0 {
		_ = w.Write(guarded(columns))
	}
	for _, r := range rows {
		_ = w.Write(guarded(r))
	}
	w.Flush()
	return buf.Bytes()
}

func guarded(cells []string) []string {
	out := make([]string, len(cells))
	for i, cell := range cells {
		out[i] = csvsafe.Cell(cell)
	}
	return out
}
