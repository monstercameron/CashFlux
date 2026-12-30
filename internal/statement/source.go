// SPDX-License-Identifier: MIT

package statement

import (
	"bytes"
	"encoding/csv"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/docx"
	"github.com/monstercameron/CashFlux/internal/jsondepth"
	"github.com/monstercameron/CashFlux/internal/ofx"
	"github.com/monstercameron/CashFlux/internal/pdftext"
	"github.com/monstercameron/CashFlux/internal/textdecode"
	"github.com/monstercameron/CashFlux/internal/txncsv"
	"github.com/monstercameron/CashFlux/internal/xlsx"
)

// Why a file cannot be opened. ErrPicture is one that only shows its content, like a photo or a scan.
var (
	ErrEmpty    = errors.New("statement: there is nothing in the file")
	ErrKind     = errors.New("statement: not a kind of file that can be read")
	ErrDamaged  = errors.New("statement: the file is damaged")
	ErrLocked   = errors.New("statement: the file is protected by a password")
	ErrPicture  = errors.New("statement: the file is a picture")
	ErrHoldings = errors.New("statement: the file lists holdings")
	ErrBackup   = errors.New("statement: the file is a backup")
)

// Source is a file split into its lines, before anything in them is read. Every line that is not
// blank is there.
type Source struct {
	// Accounts are the statements of an OFX file. A table has none.
	Accounts []ofx.Statement
	// Header are the names of the columns, or nil when the file has none.
	Header []string
	Lines  []SourceLine
	// Separator is the character between the cells. It is 0 for a text without columns, whose lines
	// begin with a day and end with an amount.
	Separator rune
	// Last is the latest day written with its year in a text without columns, or zero. LastDayFirst is that
	// day with the day first, and Shown the order that such a day in the headings can only have, or empty.
	Last, LastDayFirst time.Time
	Shown              DateOrder
	// Spreadsheet says that days may be written as the number of a day, and From1904 that such numbers
	// count from January 1, 1904.
	Spreadsheet, From1904 bool
	// Start and End are the balances that a printed statement says it begins and ends with, or empty.
	Start, End string
	// Whole says that the statement is in a currency without cents for this household, so
	// printed lines without columns may end in whole-number amounts.
	Whole bool
	// DecimalsOf returns how many decimals the amounts of a line have that names a currency, as Line.Currency and
	// Line.Mark do. Nil: all lines have those of the statement. It counts for what the lines show about the whole
	// file, such as its decimal mark: 3,200 is a thousand in yen and can be a fraction in dinars.
	DecimalsOf func(code, mark string) int
	// CutOff says that the file ends too early, like a download that broke off. Of an OFX file it is the
	// last account that ends there, of a table the last line, which is not whole.
	CutOff bool
	// Sheet is the name of the worksheet when a file has several with payments, and More are the others of them,
	// each with its own columns. They can be about several accounts.
	Sheet string
	More  []Source
	// Omitted is what the file has and Lines, Accounts and More have not.
	Omitted []Omitted
}

// SourceLine is one line of a table.
type SourceLine struct {
	// Number is where it stands in the file, from 1.
	Number int
	Raw    string
	Cells  []string
	// Section is the heading above a line of a printed statement, when that says the direction of the line.
	Section string
}

// Open splits a file into lines. It recognizes OFX and QFX, tables of text with commas, semicolons,
// tabs or bars, Excel and Word tables, and PDFs that contain text.
func Open(data []byte) (Source, error) { return OpenIn(data, "", nil) }

// OpenIn is Open when the currency of the statement and the household's currency units are known.
// A known currency without decimals in units allows printed statements without columns to end in
// whole-number amounts. When currencyCode is empty or unknown, whole numbers are never guessed as
// amounts.
func OpenIn(data []byte, currencyCode string, units currency.Units) (Source, error) {
	switch {
	case len(bytes.TrimSpace(data)) == 0:
		return Source{}, ErrEmpty
	case isPicture(data):
		return Source{}, ErrPicture
	case bytes.HasPrefix(data, []byte("%PDF")):
		return openPDF(data, currencyCode, units)
	case bytes.HasPrefix(data, []byte("PK\x03\x04")):
		return openArchive(data)
	case bytes.HasPrefix(data, []byte{0xD0, 0xCF, 0x11, 0xE0}):
		// Excel before 2007, and any Excel file with a password.
		return Source{}, ErrLocked
	}
	text, err := textdecode.Decode(data)
	text, isText := textdecode.WithoutNUL(text)
	if err != nil || !isText || !utf8.ValidString(text) {
		return Source{}, ErrKind
	}
	return OpenTextIn(text, currencyCode, units)
}

// OpenText is Open for a text that was pasted.
func OpenText(text string) (Source, error) { return OpenTextIn(text, "", nil) }

// OpenTextIn is OpenIn for a text that was pasted.
func OpenTextIn(text, currencyCode string, units currency.Units) (Source, error) {
	text = strings.TrimPrefix(text, "\ufeff")
	trimmed := strings.TrimSpace(text)
	switch {
	case trimmed == "":
		return Source{}, ErrEmpty
	case ofx.IsOFX(trimmed):
		statements, err := ofx.Read(trimmed)
		if err != nil {
			return Source{}, ErrDamaged
		}
		if len(statements) == 0 {
			return Source{}, ErrEmpty
		}
		if slices.ContainsFunc(statements, func(s ofx.Statement) bool {
			return slices.ContainsFunc(s.Transactions, func(t ofx.Transaction) bool { return overlong(t.Name, t.Memo) })
		}) {
			return Source{}, ErrDamaged
		}
		return Source{Accounts: statements, CutOff: statements[len(statements)-1].Cut, Omitted: trades(statements)}, nil
	case trimmed[0] == '{' || trimmed[0] == '[':
		return Source{}, jsonKind(trimmed)
	}
	lines := splitLines(text)
	separator, header := findHeader(lines)
	if separator == 0 {
		return listing(lines, isWholeCurrency(currencyCode, units))
	}
	records := splitRecords(lines, separator)
	if slices.ContainsFunc(records, func(r SourceLine) bool { return overlong(r.Cells...) }) {
		return Source{}, ErrDamaged
	}
	if header >= 0 {
		// A text in quotes over several lines may stand above the header.
		number := lines[header].number
		header = slices.IndexFunc(records, func(r SourceLine) bool { return r.Number == number })
	}
	s, err := table(records, header)
	s.Separator = separator
	s.CutOff = err == nil && isCut(text, separator, s)
	return s, err
}

// longestText is far more than a bank writes about a payment, and what the kernel keeps of any text. A page with
// a longer one takes minutes to draw.
const longestText = 100_000

func overlong(texts ...string) bool {
	return slices.ContainsFunc(texts, func(text string) bool { return len(text) > longestText })
}

func isWholeCurrency(code string, units currency.Units) bool {
	return currency.Valid(code) && units.Decimals(code) == 0
}

// isCut reports whether a table breaks off within its last line: no line break follows it, and it has
// fewer cells than its neighbours or a quote that nothing closes. A file that stops between two lines
// cannot be told from a whole one, and neither can one that stops within its last value.
func isCut(text string, separator rune, s Source) bool {
	if end := strings.TrimRight(text, " \t"); strings.HasSuffix(end, "\n") || strings.HasSuffix(end, "\r") {
		return false
	}
	last := s.Lines[len(s.Lines)-1]
	usual := len(s.Header)
	if len(s.Lines) > 1 {
		// Some banks leave out empty cells at the end of every line.
		if before := len(s.Lines[len(s.Lines)-2].Cells); usual == 0 || before < usual {
			usual = before
		}
	}
	if open := strings.LastIndexByte(last.Raw, '"'); strings.Count(last.Raw, `"`)%2 == 1 {
		before := strings.TrimRight(last.Raw[:open], " ")
		if before == "" || strings.HasSuffix(before, string(separator)) {
			return true
		}
	}
	if len(last.Cells) >= usual {
		return false
	}
	// A line of totals below the others is short as well. It does not begin as they do.
	for i, cell := range last.Cells[:len(last.Cells)-1] {
		if len(s.Lines) > 1 && isDay(s.Lines[len(s.Lines)-2].Cells[i]) && !isDay(cell) {
			return false
		}
	}
	if first := last.Cells[0]; len(last.Cells) == 1 && (len(s.Lines) == 1 || isDay(s.Lines[len(s.Lines)-2].Cells[0])) {
		return first != "" && first[0] >= '0' && first[0] <= '9'
	}
	return true
}

func isDay(cell string) bool {
	_, monthFirst := readDay(cell, MonthDay, dayOptions{})
	_, dayFirst := readDay(cell, DayMonth, dayOptions{})
	return monthFirst == nil || dayFirst == nil
}

func jsonKind(text string) error {
	var backup struct {
		Accounts     []json.RawMessage `json:"accounts"`
		Transactions []json.RawMessage `json:"transactions"`
	}
	if !jsondepth.Exceeds(text) && json.Unmarshal([]byte(text), &backup) == nil && (backup.Accounts != nil || backup.Transactions != nil) {
		return ErrBackup
	}
	return ErrKind
}

func isPicture(data []byte) bool {
	for _, start := range []string{"\x89PNG", "\xff\xd8\xff", "GIF8", "II*\x00", "MM\x00*"} {
		if bytes.HasPrefix(data, []byte(start)) {
			return true
		}
	}
	return len(data) > 12 && (string(data[8:12]) == "WEBP" || string(data[4:8]) == "ftyp")
}

func openPDF(data []byte, currencyCode string, units currency.Units) (Source, error) {
	text, err := pdftext.ExtractText(data)
	switch {
	case errors.Is(err, pdftext.ErrEncrypted):
		return Source{}, ErrLocked
	case errors.Is(err, pdftext.ErrNoText) && bytes.Contains(data, []byte("%%EOF")):
		return Source{}, ErrPicture
	case err != nil:
		return Source{}, ErrDamaged
	}
	s, err := OpenTextIn(text, currencyCode, units)
	if err != nil {
		// The text is there, but not in lines that say day, text and amount.
		return Source{}, ErrPicture
	}
	if n := pdftext.Pictures(data); n > 0 {
		s.Omitted = append(s.Omitted, Omitted{What: OmittedPages, Lines: n})
	}
	s.CutOff = false // The text comes out of a file that is whole.
	return s, nil
}

func openArchive(data []byte) (Source, error) {
	isXLSX, isDocx, err := sniffZip(data)
	if err != nil {
		return Source{}, ErrDamaged
	}
	var grid [][]string
	var book xlsx.Book
	switch {
	case isXLSX:
		book, err = xlsx.Open(data)
	case isDocx:
		grid, err = docx.ParseTables(data)
	default:
		// The entries come in any order, so ask the readers before giving up.
		isXLSX = true
		if book, err = xlsx.Open(data); err != nil {
			isXLSX = false
			if grid, err = docx.ParseTables(data); err != nil {
				return Source{}, ErrKind
			}
		}
	}
	if err != nil {
		return Source{}, fmt.Errorf("%w: %w", ErrDamaged, err)
	}
	if isXLSX {
		return openBook(book)
	}
	return openGrid(grid)
}

// openGrid makes a source of a table whose cells are known.
func openGrid(grid [][]string) (Source, error) {
	records := recordsOf(grid)
	header := slices.IndexFunc(records[:min(len(records), headerDepth)], func(r SourceLine) bool { return isHeader(r.Cells) })
	s, err := table(records, header)
	s.Separator = '\t'
	return s, err
}

// recordsOf are the rows of a table that are not blank.
func recordsOf(grid [][]string) []SourceLine {
	records := make([]SourceLine, 0, len(grid))
	for i, cells := range grid {
		for j := range cells {
			cells[j] = strings.Join(strings.Fields(cells[j]), " ")
		}
		raw := strings.Join(cells, "\t")
		if strings.TrimSpace(raw) != "" {
			records = append(records, SourceLine{Number: i + 1, Raw: raw, Cells: cells})
		}
	}
	return records
}

// headerDepth is how many lines may come before the names of the columns. Banks put the account and
// the period there.
const headerDepth = 25

func isHeader(cells []string) bool { return LayoutOf(cells).Usable() && !anyValue(cells) }

func table(records []SourceLine, header int) (Source, error) {
	var s Source
	switch {
	case header >= 0:
		s.Header, s.Lines = records[header].Cells, records[header+1:]
		s.omitAbove(records[:header])
	case len(records) > 0 && !anyValue(records[0].Cells):
		s.Header, s.Lines = records[0].Cells, records[1:]
	default:
		s.Lines = records
	}
	if isHoldings(s.Header) {
		return Source{}, ErrHoldings
	}
	if len(s.Lines) == 0 {
		return Source{}, ErrEmpty
	}
	for _, line := range s.Lines {
		txncsv.Name(s.Header, line.Cells)
	}
	return s, nil
}

// anyValue reports whether a line holds a day or an amount, so that it is no list of names.
func anyValue(cells []string) bool {
	return slices.ContainsFunc(cells, func(cell string) bool {
		return isDay(cell) || looksLikeAmount(cell)
	})
}

func isHoldings(header []string) bool {
	security, amount := false, false
	for _, name := range header {
		n := normalizeHeader(name)
		security = security || hasHeaderTerm(n, "symbol") || hasHeaderTerm(n, "ticker") || hasHeaderTerm(n, "isin") || hasHeaderTerm(n, "cusip")
		amount = amount || hasHeaderTerm(n, "shares") || hasHeaderTerm(n, "quantity") || hasHeaderTerm(n, "units")
	}
	return security && amount && LayoutOf(header).Day < 0
}

type textLine struct {
	number int
	text   string
}

func splitLines(text string) []textLine {
	var out []textLine
	for i, line := range strings.Split(strings.NewReplacer("\r\n", "\n", "\r", "\n").Replace(text), "\n") {
		if strings.TrimSpace(line) != "" {
			out = append(out, textLine{i + 1, line})
		}
	}
	return out
}

var separators = []rune{',', ';', '\t', '|'}

// findHeader returns the character between the columns and the line with their names, or -1. The
// separator is 0 for a text that has no columns.
func findHeader(lines []textLine) (separator rune, header int) {
	for i, line := range lines[:min(len(lines), headerDepth)] {
		best := 0
		for _, candidate := range separators {
			if cells := splitCells(line.text, candidate); len(cells) > best && isHeader(cells) {
				separator, best = candidate, len(cells)
			}
		}
		if best > 0 {
			return separator, i
		}
	}
	// Without names, the one that divides most lines into the same number of parts.
	most := 0
	for _, candidate := range separators {
		counts := map[int]int{}
		for _, line := range lines {
			cells := splitCells(line.text, candidate)
			// Thousands commas inside a space-separated statement line must not be taken for CSV columns.
			if candidate == ',' && startsWithDay.MatchString(line.text) && !slices.ContainsFunc(cells, isDay) {
				continue
			}
			counts[len(cells)]++
		}
		for parts, n := range counts {
			if parts >= 3 && n*4 >= len(lines)*3 && n > most {
				separator, most = candidate, n
			}
		}
	}
	return separator, -1
}

// maxRecordLines is how many lines a text in quotes may go over. More than that is a quote that was
// never closed, which must not swallow the rest of the file.
const maxRecordLines = 10

// splitRecords splits lines into cells. A text in quotes may contain line breaks.
func splitRecords(lines []textLine, separator rune) []SourceLine {
	var out []SourceLine
	for i := 0; i < len(lines); {
		used, raw := 1, lines[i].text
		if strings.Count(raw, `"`)%2 == 1 {
			joined := raw
			for n := 1; n < maxRecordLines && i+n < len(lines); n++ {
				joined += "\n" + lines[i+n].text
				if strings.Count(joined, `"`)%2 == 0 {
					used, raw = n+1, joined
					break
				}
			}
		}
		out = append(out, SourceLine{Number: lines[i].number, Raw: raw, Cells: splitCells(raw, separator)})
		i += used
	}
	return out
}

// splitCells splits one line. What is not proper CSV is split at every separator.
func splitCells(raw string, separator rune) []string {
	r := csv.NewReader(strings.NewReader(raw))
	r.Comma, r.FieldsPerRecord, r.LazyQuotes, r.TrimLeadingSpace = separator, -1, true, separator != '\t'
	cells, err := r.Read()
	if rest, _ := r.Read(); err != nil || rest != nil {
		cells = strings.Split(raw, string(separator))
	}
	for i := range cells {
		cells[i] = strings.TrimSpace(cells[i])
	}
	return cells
}

// Cut returns the cells of a line that was kept as it stood in the file.
func (s Source) Cut(raw string) []string {
	switch {
	case s.Spreadsheet:
		return strings.Split(raw, "\t")
	case s.Separator == 0:
		return listed(raw, s.Whole)
	}
	cells := splitCells(raw, s.Separator)
	txncsv.Name(s.Header, cells)
	return cells
}
