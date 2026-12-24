// SPDX-License-Identifier: MIT

package statement

import (
	"archive/zip"
	"bytes"
	"fmt"
	"io"
	"strings"

	"github.com/monstercameron/CashFlux/internal/docx"
	"github.com/monstercameron/CashFlux/internal/ofx"
	"github.com/monstercameron/CashFlux/internal/pdftext"
	"github.com/monstercameron/CashFlux/internal/textdecode"
	"github.com/monstercameron/CashFlux/internal/xlsx"
)

const (
	// maxParseAnyBytes caps the raw bytes ParseAny reads from r.
	maxParseAnyBytes = 50 << 20
	// maxZipEntries caps the number of ZIP entries sniffZip inspects.
	maxZipEntries = 1_000
)

// ParseAny detects the format of r and parses it into rows.
//
// Detection order (by magic bytes / prefix):
//  1. PK\x03\x04  → ZIP-based format; sniff central directory for "xl/" (XLSX) or "word/" (DOCX).
//  2. %PDF        → PDF text extraction then delimited parse.
//  3. OFX markers → OFX 1.x SGML or OFX 2.x XML.
//  4. Anything else → delimited (CSV/TSV/etc.) via Parse.
func ParseAny(r io.Reader, decimals int) ([]Row, error) {
	data, err := io.ReadAll(io.LimitReader(r, maxParseAnyBytes+1))
	if err != nil {
		return nil, err
	}
	if len(data) > maxParseAnyBytes {
		return nil, fmt.Errorf("statement: file exceeds %d byte limit", maxParseAnyBytes)
	}

	// Strip UTF-8 BOM before any inspection.
	data = bytes.TrimPrefix(data, []byte{0xEF, 0xBB, 0xBF})

	// ── ZIP-based formats (XLSX / DOCX) ─────────────────────────────────────
	if bytes.HasPrefix(data, []byte("PK\x03\x04")) {
		return parseZipFormat(data, decimals)
	}

	// ── PDF ──────────────────────────────────────────────────────────────────
	if bytes.HasPrefix(data, []byte("%PDF")) {
		return parsePDF(data, decimals)
	}
	decoded, err := textdecode.Decode(data)
	if err != nil {
		return nil, fmt.Errorf("statement: decode text: %w", err)
	}
	data = []byte(decoded)

	// ── OFX / QFX ────────────────────────────────────────────────────────────
	trimmed := strings.TrimSpace(string(data))
	isOFX := strings.HasPrefix(trimmed, "OFXHEADER:") ||
		strings.HasPrefix(trimmed, "<?xml") ||
		strings.HasPrefix(trimmed, "<?OFX") ||
		strings.HasPrefix(trimmed, "<OFX")
	if isOFX {
		ofxRows, err := ofx.Parse(bytes.NewReader([]byte(trimmed)), decimals)
		if err != nil {
			return nil, err
		}
		rows := make([]Row, 0, len(ofxRows))
		for _, or_ := range ofxRows {
			rows = append(rows, Row{
				Date:        or_.Date,
				Description: or_.Description,
				Amount:      or_.Amount,
				FITID:       or_.FITID,
			})
		}
		return rows, nil
	}

	// ── Delimited (CSV / TSV / etc.) ─────────────────────────────────────────
	stmt, err := Parse(trimmed, decimals)
	if err != nil {
		return nil, err
	}
	if len(stmt.Errors) > 0 && len(stmt.Rows) == 0 {
		return nil, fmt.Errorf("statement: parse errors: %v", stmt.Errors[0])
	}
	return stmt.Rows, nil
}

// parseZipFormat opens data as a ZIP, detects whether it is an XLSX or DOCX,
// parses accordingly, and feeds the resulting grid through the column mapper.
func parseZipFormat(data []byte, decimals int) ([]Row, error) {
	isXLSX, isDocx, err := sniffZip(data)
	if err != nil {
		return nil, err
	}

	switch {
	case isXLSX:
		grid, err := xlsx.Parse(data)
		if err != nil {
			return nil, fmt.Errorf("statement: xlsx: %w", err)
		}
		return gridToRows(grid, decimals)

	case isDocx:
		grid, err := docx.ParseTables(data)
		if err != nil {
			return nil, fmt.Errorf("statement: docx: %w", err)
		}
		return gridToRows(grid, decimals)

	default:
		return nil, fmt.Errorf("statement: ZIP archive is neither XLSX nor DOCX (no xl/ or word/ entries detected)")
	}
}

// sniffZip inspects the ZIP central directory to detect whether data is an
// XLSX archive (entries under xl/) or a DOCX archive (entries under word/).
// Reading the central directory handles streaming ZIP writers (Excel, Word,
// Go's archive/zip) that write general-purpose bit 3 data descriptors with
// zeroed sizes in local file headers.
func sniffZip(data []byte) (isXLSX, isDocx bool, err error) {
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return false, false, nil
	}
	if len(zr.File) > maxZipEntries {
		return false, false, fmt.Errorf("statement: zip entry count %d exceeds limit %d", len(zr.File), maxZipEntries)
	}
	for _, f := range zr.File {
		if strings.HasPrefix(f.Name, "xl/") {
			return true, false, nil
		}
		if strings.HasPrefix(f.Name, "word/") {
			return false, true, nil
		}
	}
	return false, false, nil
}

// parsePDF extracts text from a PDF and feeds it through the delimited parser.
// Many bank PDFs embed tab- or comma-separated transaction tables in their
// content streams; this path handles those. Image-only and encrypted PDFs
// propagate the pdftext sentinel errors (ErrNoText / ErrEncrypted).
func parsePDF(data []byte, decimals int) ([]Row, error) {
	text, err := pdftext.ExtractText(data)
	if err != nil {
		return nil, fmt.Errorf("statement: pdf: %w", err)
	}
	stmt, err := Parse(text, decimals)
	if err != nil {
		return nil, fmt.Errorf("statement: pdf → delimited: %w", err)
	}
	if len(stmt.Errors) > 0 && len(stmt.Rows) == 0 {
		return nil, fmt.Errorf("statement: pdf → delimited parse errors: %v", stmt.Errors[0])
	}
	return stmt.Rows, nil
}

// gridToRows maps a [][]string grid (header row + data rows) through the
// statement column mapper and normaliser by converting it to a tab-separated
// string and re-using Parse. Tabs inside cell values are replaced with spaces
// so they do not disrupt the delimiter.
func gridToRows(grid [][]string, decimals int) ([]Row, error) {
	if len(grid) == 0 {
		return nil, nil
	}
	var sb strings.Builder
	for ri, row := range grid {
		for ci, cell := range row {
			if ci > 0 {
				sb.WriteByte('\t')
			}
			sb.WriteString(strings.ReplaceAll(cell, "\t", " "))
		}
		if ri < len(grid)-1 {
			sb.WriteByte('\n')
		}
	}
	stmt, err := Parse(sb.String(), decimals)
	if err != nil {
		return nil, err
	}
	if len(stmt.Errors) > 0 && len(stmt.Rows) == 0 {
		return nil, fmt.Errorf("statement: grid parse errors: %v", stmt.Errors[0])
	}
	return stmt.Rows, nil
}
