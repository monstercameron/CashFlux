// SPDX-License-Identifier: MIT

package statement

import (
	"slices"
	"strings"

	"github.com/monstercameron/CashFlux/internal/ofx"
	"github.com/monstercameron/CashFlux/internal/xlsx"
)

// What is a part of a file that was not read.
type What string

// A file is read whole, or it says what was left out.
const (
	// OmittedSheet is a worksheet without payments, or one that is hidden. Name is what it is called.
	OmittedSheet What = "sheet"
	// OmittedPages are pages of a PDF that show pictures and no text. Lines is how many there are.
	OmittedPages What = "pages"
	// OmittedUndated are lines of a text that end with an amount and begin with no day, such as sums. Name
	// is the first of them.
	OmittedUndated What = "undated"
	// OmittedAbove are lines with a day and an amount above the names of the columns. Name is the first.
	OmittedAbove What = "above"
	// OmittedTrades are purchases and sales in an investment account. Name is the account.
	OmittedTrades What = "trades"
)

// Omitted is a part of a file that is not among its lines, and how many lines that has.
type Omitted struct {
	What  What   `json:"what"`
	Name  string `json:"name,omitempty"`
	Lines int    `json:"lines"`
}

// openBook reads all worksheets that have payments. One without, such as a summary, is named, and so is a
// hidden one: nobody who opens the file sees what is on it.
func openBook(book xlsx.Book) (Source, error) {
	type opened struct {
		Source
		err     error
		records int
		read    bool
	}
	var sheets []opened
	for _, sheet := range book.Sheets {
		records := len(recordsOf(sheet.Rows))
		if records == 0 {
			continue
		}
		s, err := openGrid(sheet.Rows)
		s.Spreadsheet, s.From1904, s.Sheet = true, book.From1904, sheet.Name
		sheets = append(sheets, opened{s, err, records, err == nil && !sheet.Hidden && s.hasPayments()})
	}
	if len(sheets) == 0 {
		return Source{}, ErrEmpty
	}
	if !slices.ContainsFunc(sheets, func(s opened) bool { return s.read }) {
		// Its lines are asked about, or the reason is that of the first sheet.
		at := max(slices.IndexFunc(sheets, func(s opened) bool { return s.err == nil }), 0)
		if sheets[at].err != nil {
			return Source{}, sheets[at].err
		}
		sheets[at].read = true
	}
	var read []Source
	var omitted []Omitted
	for _, s := range sheets {
		if s.read {
			read = append(read, s.Source)
		} else {
			omitted = append(omitted, Omitted{What: OmittedSheet, Name: s.Sheet, Lines: s.records})
		}
	}
	out := read[0]
	if out.More = read[1:]; len(read) == 1 {
		out.Sheet = ""
	}
	out.Omitted = append(out.Omitted, omitted...)
	return out, nil
}

// hasPayments reports whether a table has the columns of payments, or a line with a day and an amount.
func (s Source) hasPayments() bool {
	return isHeader(s.Header) || slices.ContainsFunc(s.Lines, func(l SourceLine) bool { return dated(l.Cells) })
}

// dated reports whether one of the cells is a day and another one an amount.
func dated(cells []string) bool {
	day := slices.IndexFunc(cells, isDay)
	return day >= 0 && slices.ContainsFunc(cells, func(cell string) bool { return cell != cells[day] && !isDay(cell) && looksLikeAmount(cell) })
}

// omitAbove notes the lines above the names of the columns that could be payments.
func (s *Source) omitAbove(records []SourceLine) {
	for _, r := range records {
		if dated(r.Cells) {
			s.omit(OmittedAbove, strings.Join(strings.Fields(r.Raw), " "))
		}
	}
}

// omit counts one more line that is left out, and keeps the text of the first one.
func (s *Source) omit(what What, text string) {
	at := slices.IndexFunc(s.Omitted, func(o Omitted) bool { return o.What == what })
	if at < 0 {
		at = len(s.Omitted)
		s.Omitted = append(s.Omitted, Omitted{What: what, Name: text})
	}
	s.Omitted[at].Lines++
}

// trades are the purchases and sales of the investment accounts in an OFX file.
func trades(statements []ofx.Statement) []Omitted {
	var out []Omitted
	for _, s := range statements {
		if s.Trades > 0 {
			out = append(out, Omitted{What: OmittedTrades, Name: s.AccountID, Lines: s.Trades})
		}
	}
	return out
}
