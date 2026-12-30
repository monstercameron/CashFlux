// SPDX-License-Identifier: MIT

// Package xlsx provides a minimal pure-Go reader for .xlsx files (Office Open XML
// SpreadsheetML). It opens the zip archive, reads the shared-strings table and all
// worksheets, and returns their rows as [][]string.
//
// Zip-bomb guard: the decompressed bytes that are read are capped at 50 MB together and
// the number of zip entries at 1 000; either limit exceeded returns an error.
//
// Pure Go, stdlib only (archive/zip, encoding/xml, bytes). No syscall/js.
package xlsx

import (
	"archive/zip"
	"bytes"
	"cmp"
	"encoding/xml"
	"fmt"
	"io"
	"math/big"
	"path"
	"slices"
	"strconv"
	"strings"
)

const (
	// maxDecompressedBytes is the zip-bomb size cap for all that is read (50 MB).
	maxDecompressedBytes = 50 << 20
	// maxZipEntries is the zip-bomb entry-count cap.
	maxZipEntries = 1_000
	// maxColumns is how many columns a worksheet can have: the last one is XFD.
	// https://support.microsoft.com/en-us/office/excel-specifications-and-limits-1672b34d-7043-467e-8e27-269d656771c3
	maxColumns = 16_384
	// maxCells caps the padded rows together, which can be far larger than the file.
	maxCells = 5_000_000
)

// Sheet is one worksheet.
type Sheet struct {
	Name string
	// Hidden: a person who opens the file does not see it.
	Hidden bool
	// Rows are the cells in column order. Sparse rows are padded to the last non-empty column with
	// empty strings.
	Rows [][]string
}

// Book is a whole file.
type Book struct {
	// Sheets come in the order of their tabs.
	Sheets []Sheet
	// From1904 says that the number of a day counts from January 1, 1904 and not from 1900, as in files
	// that Excel for the Mac made: https://support.microsoft.com/en-us/office/date-systems-in-excel-e7fe7167-48a9-4b96-bb53-5612a800b487
	From1904 bool
}

// Parse returns the rows of the first worksheet.
func Parse(data []byte) ([][]string, error) {
	book, err := Open(data)
	if err != nil {
		return nil, err
	}
	return book.Sheets[0].Rows, nil
}

// Open reads all worksheets of an .xlsx zip archive. There is at least one.
func Open(data []byte) (Book, error) {
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return Book{}, fmt.Errorf("xlsx: open zip: %w", err)
	}
	if len(zr.File) > maxZipEntries {
		return Book{}, fmt.Errorf("xlsx: zip entry count %d exceeds limit %d", len(zr.File), maxZipEntries)
	}
	a := archive{files: make(map[string]*zip.File, len(zr.File)), room: maxDecompressedBytes, cells: maxCells}
	for _, f := range zr.File {
		a.files[f.Name] = f
	}
	var book workbook
	if err := a.decode("xl/workbook.xml", &book); err != nil {
		return Book{}, err
	}
	shared, err := a.sharedStrings()
	if err != nil {
		return Book{}, err
	}
	tabs, err := a.tabs(book)
	if err != nil {
		return Book{}, err
	}
	out := Book{From1904: book.Properties.From1904 == "1" || strings.EqualFold(book.Properties.From1904, "true")}
	for _, t := range tabs {
		b, err := a.read(t.file)
		if err != nil {
			return Book{}, fmt.Errorf("xlsx: read %s: %w", t.file, err)
		}
		rows, err := parseSheet(b, shared, &a.cells)
		if err != nil {
			return Book{}, fmt.Errorf("xlsx: parse %s: %w", t.file, err)
		}
		out.Sheets = append(out.Sheets, Sheet{Name: t.name, Hidden: t.hidden, Rows: rows})
	}
	return out, nil
}

// archive is the zip file with what may still be read of it.
type archive struct {
	files map[string]*zip.File
	room  int64 // bytes
	cells int
}

func (a *archive) read(name string) ([]byte, error) {
	b, err := readZipEntry(a.files[name], a.room)
	a.room -= int64(len(b))
	return b, err
}

// decode reads a part of the file, if there is one of this name.
func (a *archive) decode(name string, to any) error {
	if a.files[name] == nil {
		return nil
	}
	b, err := a.read(name)
	if err != nil {
		return fmt.Errorf("xlsx: read %s: %w", name, err)
	}
	if err := xml.Unmarshal(b, to); err != nil {
		return fmt.Errorf("xlsx: parse %s: %w", name, err)
	}
	return nil
}

// sharedStrings are absent when all cells are inline or numeric.
func (a *archive) sharedStrings() ([]string, error) {
	const name = "xl/sharedStrings.xml"
	if a.files[name] == nil {
		return nil, nil
	}
	b, err := a.read(name)
	if err != nil {
		return nil, fmt.Errorf("xlsx: read sharedStrings.xml: %w", err)
	}
	shared, err := parseSharedStrings(b)
	if err != nil {
		return nil, fmt.Errorf("xlsx: parse sharedStrings.xml: %w", err)
	}
	return shared, nil
}

// workbook lists the tabs, and relations the files they are in.
type workbook struct {
	Properties struct {
		From1904 string `xml:"date1904,attr"`
	} `xml:"workbookPr"`
	Sheets []struct {
		Name       string     `xml:"name,attr"`
		State      string     `xml:"state,attr"`
		Attributes []xml.Attr `xml:",any,attr"`
	} `xml:"sheets>sheet"`
}

type relations struct {
	All []struct {
		ID     string `xml:"Id,attr"`
		Target string `xml:"Target,attr"`
	} `xml:"Relationship"`
}

// tab is a worksheet before it is read.
type tab struct {
	name, file string
	hidden     bool
}

const sheetFolder = "xl/worksheets/"

// tabs returns the worksheets in their order. Those that the list of tabs does not lead to come after the
// others by the number in the name of their file, so that none is passed over. A chart is no worksheet.
func (a *archive) tabs(book workbook) ([]tab, error) {
	var related relations
	if err := a.decode("xl/_rels/workbook.xml.rels", &related); err != nil {
		return nil, err
	}
	at := map[string]string{}
	for _, r := range related.All {
		file := strings.TrimPrefix(r.Target, "/")
		if !strings.HasPrefix(r.Target, "/") {
			file = path.Join("xl", r.Target)
		}
		at[r.ID] = file
	}
	var out []tab
	used := map[string]bool{}
	for i, s := range book.Sheets {
		file := ""
		for _, attribute := range s.Attributes {
			if attribute.Name.Local == "id" {
				file = at[attribute.Value]
			}
		}
		if len(related.All) == 0 {
			file = sheetFolder + "sheet" + strconv.Itoa(i+1) + ".xml"
		}
		if a.files[file] == nil || !strings.HasPrefix(file, sheetFolder) || used[file] {
			continue
		}
		used[file] = true
		out = append(out, tab{name: s.Name, file: file, hidden: s.State != "" && s.State != "visible"})
	}
	var rest []tab
	for name := range a.files {
		if strings.HasPrefix(name, sheetFolder) && path.Dir(name)+"/" == sheetFolder && path.Ext(name) == ".xml" && !used[name] {
			rest = append(rest, tab{name: strings.TrimSuffix(path.Base(name), ".xml"), file: name})
		}
	}
	slices.SortFunc(rest, func(x, y tab) int { return cmp.Or(len(x.file)-len(y.file), strings.Compare(x.file, y.file)) })
	if out = append(out, rest...); len(out) == 0 {
		return nil, fmt.Errorf("xlsx: there is no worksheet in the archive")
	}
	return out, nil
}

// readZipEntry decompresses one zip entry of at most room bytes.
func readZipEntry(f *zip.File, room int64) ([]byte, error) {
	rc, err := f.Open()
	if err != nil {
		return nil, err
	}
	defer rc.Close()
	lr := io.LimitReader(rc, room+1)
	b, err := io.ReadAll(lr)
	if err != nil {
		return nil, err
	}
	if int64(len(b)) > room {
		return nil, fmt.Errorf("decompressed size exceeds the limit of %d bytes", maxDecompressedBytes)
	}
	return b, nil
}

// ── Shared strings ────────────────────────────────────────────────────────────

type sst struct {
	Items []siItem `xml:"si"`
}

type siItem struct {
	T    string  `xml:"t"` // plain string
	Runs []rtRun `xml:"r"` // rich-text runs
}

type rtRun struct {
	T string `xml:"t"`
}

// text returns the full string value, merging rich-text runs when present.
func (si siItem) text() string {
	if si.T != "" {
		return si.T
	}
	var sb strings.Builder
	for _, r := range si.Runs {
		sb.WriteString(r.T)
	}
	return sb.String()
}

func parseSharedStrings(data []byte) ([]string, error) {
	var s sst
	if err := xml.Unmarshal(data, &s); err != nil {
		return nil, err
	}
	out := make([]string, len(s.Items))
	for i, item := range s.Items {
		out[i] = item.text()
	}
	return out, nil
}

// ── Worksheet ─────────────────────────────────────────────────────────────────

type sheetData struct {
	Rows []wsRow `xml:"sheetData>row"`
}

type wsRow struct {
	Cells []wsCell `xml:"c"`
}

type wsCell struct {
	Ref  string  `xml:"r,attr"` // e.g. "B3", or empty for the one after the cell before
	Type string  `xml:"t,attr"` // "s"=shared-string, "inlineStr", "str", "b", ""=number
	V    string  `xml:"v"`      // numeric value or shared-string index
	IS   isValue `xml:"is"`     // inline string container
}

type isValue struct {
	T    string  `xml:"t"`
	Runs []rtRun `xml:"r"`
}

func (is isValue) text() string {
	if is.T != "" {
		return is.T
	}
	var sb strings.Builder
	for _, r := range is.Runs {
		sb.WriteString(r.T)
	}
	return sb.String()
}

// colLetters extracts the leading letter(s) from a cell ref like "AB12".
func colLetters(ref string) string {
	for i, ch := range ref {
		if ch >= '0' && ch <= '9' {
			return ref[:i]
		}
	}
	return ref
}

// colIndex converts column letters (A, B, … Z, AA, AB, …) to a 0-based index. It is maxColumns or more
// for letters beyond the last column.
func colIndex(letters string) int {
	idx := 0
	for _, ch := range strings.ToUpper(letters) {
		if idx = idx*26 + int(ch-'A'+1); idx > maxColumns {
			break
		}
	}
	return idx - 1
}

// parseSheet reads a worksheet that has at most this many cells, and takes them off.
func parseSheet(data []byte, shared []string, room *int) ([][]string, error) {
	var sd sheetData
	if err := xml.Unmarshal(data, &sd); err != nil {
		return nil, err
	}

	rows := make([][]string, 0, len(sd.Rows))
	for _, wsrow := range sd.Rows {
		if len(wsrow.Cells) == 0 {
			rows = append(rows, []string{})
			continue
		}

		// Find the rightmost column in this row.
		columns, maxCol, last := make([]int, len(wsrow.Cells)), 0, -1
		for i, c := range wsrow.Cells {
			at := last + 1
			if letters := colLetters(c.Ref); letters != "" {
				at = colIndex(letters)
			}
			columns[i], last = at, at
			maxCol = max(maxCol, at)
		}

		if maxCol >= maxColumns {
			return nil, fmt.Errorf("a cell is in a column after XFD, the last one there is")
		}
		if *room -= maxCol + 1; *room < 0 {
			return nil, fmt.Errorf("the file has more than %d cells", maxCells)
		}

		row := make([]string, maxCol+1)
		for i, c := range wsrow.Cells {
			if columns[i] >= 0 {
				row[columns[i]] = cellString(c, shared)
			}
		}
		rows = append(rows, row)
	}
	return rows, nil
}

// cellString resolves a cell to its display string.
func cellString(c wsCell, shared []string) string {
	switch c.Type {
	case "s":
		// Shared string: V is the 0-based index.
		if idx, err := strconv.Atoi(strings.TrimSpace(c.V)); err == nil && idx >= 0 && idx < len(shared) {
			return shared[idx]
		}
		return c.V
	case "inlineStr":
		return c.IS.text()
	case "str":
		return c.V // formula result cached as string
	case "b":
		if c.V == "1" {
			return "TRUE"
		}
		return "FALSE"
	default:
		return number(c.V)
	}
}

// number returns a number, or the number of a day, as Excel shows it. A file holds the binary number
// closest to what was typed, so 42.37 is stored as 42.369999999999997; only 15 digits of it mean
// something (https://learn.microsoft.com/en-us/office/troubleshoot/excel/floating-point-arithmetic-inaccurate-result).
func number(stored string) string {
	stored = strings.TrimSpace(stored)
	n, _, err := big.ParseFloat(stored, 10, 256, big.ToNearestEven)
	if err != nil || n.IsInf() {
		return stored
	}
	if size := n.MantExp(nil); size > 256 || size < -256 {
		return stored // no amount and no day is that large or small
	}
	return plain(n.Text('e', 14))
}

// plain writes a number like -4.23700000000000e+01 without an exponent: -42.37.
func plain(scientific string) string {
	mantissa, exponent, _ := strings.Cut(scientific, "e")
	sign := ""
	if strings.HasPrefix(mantissa, "-") {
		sign, mantissa = "-", mantissa[1:]
	}
	digits := strings.TrimRight(strings.Replace(mantissa, ".", "", 1), "0")
	if digits == "" {
		return "0"
	}
	point, _ := strconv.Atoi(exponent)
	point++
	switch {
	case point <= 0:
		return sign + "0." + strings.Repeat("0", -point) + digits
	case point >= len(digits):
		return sign + digits + strings.Repeat("0", point-len(digits))
	}
	return sign + digits[:point] + "." + digits[point:]
}
