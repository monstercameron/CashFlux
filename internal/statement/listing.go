// SPDX-License-Identifier: MIT

package statement

import (
	"regexp"
	"strings"
)

const (
	printedDay    = `(?:\d{1,2}[/.-]\d{1,2}(?:[/.-]\d{2,4})?|\d{4}-\d{2}-\d{2}|[A-Z][a-z]{2,8}\.? \d{1,2}(?:, ?\d{4})?|\d{1,2} [A-Z][a-z]{2,8}(?: \d{4})?)`
	printedAmount = `[-+(\x{2212}]?[$£€¥]?[-\x{2212}]?\d[\d.,']*[.,]\d{2,3}\)?-?(?: ?(?:CR|DR))?`
)

var (
	// A statement often prints the day of the payment and that of the posting. The first one counts.
	startsWithDay  = regexp.MustCompile(`^\s*(` + printedDay + `)(?:\s+` + printedDay + `)?\s+(.*)$`)
	endsWithAmount = regexp.MustCompile(`^(.*?)\s+(` + printedAmount + `)(?:\s+(` + printedAmount + `))?\s*$`)
	fullDay        = regexp.MustCompile(`\b(?:\d{1,2}/\d{1,2}/\d{4}|\d{4}-\d{2}-\d{2}|[A-Z][a-z]{2,8}\.? \d{1,2}, ?\d{4}|\d{1,2} [A-Z][a-z]{2,8} \d{4})\b`)
)

// listed returns the day, the text, the amount and the balance of a line of a printed statement.
// What is missing is empty.
func listed(raw string) []string {
	parts := startsWithDay.FindStringSubmatch(raw)
	if parts == nil {
		return []string{"", strings.TrimSpace(raw), "", ""}
	}
	if values := endsWithAmount.FindStringSubmatch(" " + parts[2]); values != nil {
		return []string{parts[1], strings.TrimSpace(values[1]), values[2], values[3]}
	}
	return []string{parts[1], strings.TrimSpace(parts[2]), "", ""}
}

// listing reads a text without columns: the lines that begin with a day. Everything else on a printed
// statement is headings, addresses and sums. When no more of those lines have an amount than have
// none, the text was not kept in lines, and it is refused.
func listing(lines []textLine) (Source, error) {
	var s Source
	whole := 0
	for _, line := range lines {
		for _, day := range fullDay.FindAllString(line.text, -1) {
			if t, err := readDay(day, MonthDay, dayOptions{}); err == nil && t.After(s.Last) {
				s.Last = t
			}
		}
		cells := listed(line.text)
		if cells[0] == "" {
			continue
		}
		if cells[2] != "" {
			whole++
		}
		s.Lines = append(s.Lines, SourceLine{Number: line.number, Raw: line.text, Cells: cells})
	}
	if whole*2 <= len(s.Lines) {
		return Source{}, ErrKind
	}
	return s, nil
}
