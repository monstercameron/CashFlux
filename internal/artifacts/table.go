// SPDX-License-Identifier: MIT

package artifacts

import (
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"strings"

	"github.com/monstercameron/CashFlux/internal/textdecode"
)

// ErrNotTable means that a file cannot be read as a table.
var ErrNotTable = errors.New("artifacts: the file is not a table")

// separators are what can stand between two cells, the usual one first.
var separators = []rune{',', ';', '\t', '|'}

// ParseCSV reads a table: the first row holds the headings. Cells are as they are in the file. Every
// row, the headings too, gets as many cells as the widest one has, so that nothing is left out. The
// separator is found by itself, and a mark of the encoding at the start of the file is no part of the
// first heading.
func ParseCSV(data []byte) (columns []string, rows [][]string, err error) {
	text, err := textdecode.Decode(data)
	if err != nil {
		return nil, nil, fmt.Errorf("%w: %w", ErrNotTable, err)
	}
	text, isText := textdecode.WithoutNUL(text)
	if !isText || strings.TrimSpace(text) == "" {
		return nil, nil, ErrNotTable
	}
	reader := newReader(text, separatorOf(text))
	width := 0
	var records [][]string
	for {
		record, err := reader.Read()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, nil, fmt.Errorf("%w: %w", ErrNotTable, err)
		}
		width = max(width, len(record))
		records = append(records, record)
	}
	for i, record := range records {
		if len(record) < width {
			records[i] = append(record, make([]string, width-len(record))...)
		}
	}
	return records[0], records[1:], nil
}

func newReader(text string, separator rune) *csv.Reader {
	r := csv.NewReader(strings.NewReader(text))
	r.Comma, r.FieldsPerRecord, r.LazyQuotes = separator, -1, true
	return r
}

// looked is how many rows separatorOf reads.
const looked = 20

// separatorOf returns what divides the headings, and most of the first rows into as many cells as there
// are headings. A text that nothing divides is a table with one column.
func separatorOf(text string) rune {
	best, bestRows, bestCells := separators[0], 0, 1
	for _, separator := range separators {
		reader := newReader(text, separator)
		cells, rows := 0, 0
		for range looked {
			record, err := reader.Read()
			if err != nil {
				break
			}
			if cells == 0 {
				cells = len(record)
			}
			if len(record) == cells {
				rows++
			}
		}
		if cells > 1 && (rows > bestRows || rows == bestRows && cells > bestCells) {
			best, bestRows, bestCells = separator, rows, cells
		}
	}
	return best
}
