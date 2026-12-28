// SPDX-License-Identifier: MIT

package statement

import (
	"regexp"
	"strings"
)

const (
	printedDay         = `(?:\d{1,2}[/.-]\d{1,2}(?:[/.-]\d{2,4})?|\d{4}-\d{2}-\d{2}|[A-Z][a-z]{2,8}\.? \d{1,2}(?:, ?\d{4})?|\d{1,2} [A-Z][a-z]{2,8}(?: \d{4})?)`
	printedAmount      = `[-+(\x{2212}]?[$£€¥]?[-\x{2212}]?\d[\d.,']*[.,]\d{2,3}\)?-?(?: ?(?:CR|DR))?`
	printedWholeNumber = `(?:[1-9]\d{0,2}(?:[,.']\d{3})+|[1-9]\d*|0)(?:[.,]\d{2,3})?`
	printedWhole       = `[-+(\x{2212}]?(?:[$£€¥] ?)?[-\x{2212}]?` + printedWholeNumber + `\)?-?(?: ?(?:CR|DR))?`
)

var (
	// A statement often prints the day of the payment and that of the posting. The first one counts.
	startsWithDay    = regexp.MustCompile(`^\s*(` + printedDay + `)(?:\s+` + printedDay + `)?\s+(.*)$`)
	endsWithAmount   = regexp.MustCompile(`^(.*?)\s+(` + printedAmount + `)(?:\s+(` + printedAmount + `))?\s*$`)
	endsWithWholeOne = regexp.MustCompile(`^(.*?)\s+(` + printedWhole + `)\s*$`)
	endsWithWholeTwo = regexp.MustCompile(`^(.*?)\s+(` + printedWhole + `)\s+(` + printedWhole + `)\s*$`)
	fullDay          = regexp.MustCompile(`\b(?:\d{1,2}/\d{1,2}/\d{4}|\d{4}-\d{2}-\d{2}|[A-Z][a-z]{2,8}\.? \d{1,2}, ?\d{4}|\d{1,2} [A-Z][a-z]{2,8} \d{4})\b`)
)

// markedWhole reports whether a whole-number token carries a sign, currency symbol, thousands
// separator, decimal mark, or CR/DR marker, distinguishing it from a bare integer such as a store
// number, year, card ending, or reference number.
func markedWhole(token string) bool {
	upper := strings.ToUpper(token)
	return strings.ContainsAny(token, ".,'-+($£€¥\u2212") ||
		strings.HasSuffix(upper, "CR") || strings.HasSuffix(upper, "DR")
}

// isLabelForNumber reports whether the last word of text introduces an identifier (reference
// number, card ending, account or invoice number) rather than a bare whole-number amount.
func isLabelForNumber(text string) bool {
	fields := strings.Fields(text)
	if len(fields) == 0 {
		return false
	}
	last := strings.ToLower(strings.TrimRight(fields[len(fields)-1], ".:#"))
	switch last {
	case "ref", "reference", "ending", "no", "num", "number", "id", "acct", "auth", "conf":
		return true
	}
	return false
}

// endsMarked reports whether a text ends with a whole number that is written like an amount.
func endsMarked(text string) bool {
	found := endsWithWholeOne.FindStringSubmatch(" " + text)
	return found != nil && markedWhole(found[2])
}

// listed returns the day, the text, the amount and the balance of a line of a printed statement.
// When whole is true, the currency is known to have no decimals, so whole-number amounts are
// accepted. What is missing is empty.
func listed(raw string, whole bool) []string {
	parts := startsWithDay.FindStringSubmatch(raw)
	if parts == nil {
		return []string{"", strings.TrimSpace(raw), "", ""}
	}
	if whole {
		if values := endsWithWholeTwo.FindStringSubmatch(" " + parts[2]); values != nil && markedWhole(values[2]) {
			return []string{parts[1], strings.TrimSpace(values[1]), values[2], values[3]}
		}
		if values := endsWithWholeOne.FindStringSubmatch(" " + parts[2]); values != nil {
			if markedWhole(values[2]) || !isLabelForNumber(values[1]) {
				return []string{parts[1], strings.TrimSpace(values[1]), values[2], ""}
			}
		}
		return []string{parts[1], strings.TrimSpace(parts[2]), "", ""}
	}
	if values := endsWithAmount.FindStringSubmatch(" " + parts[2]); values != nil {
		return []string{parts[1], strings.TrimSpace(values[1]), values[2], values[3]}
	}
	return []string{parts[1], strings.TrimSpace(parts[2]), "", ""}
}

// listing reads a text without columns: the lines that begin with a day. Everything else on a printed
// statement is headings, addresses and sums; what ends with an amount is noted as left out, since some
// banks print the day of several payments only once. When no more of those lines have an amount than have
// none, the text was not kept in lines, and it is refused.
func listing(lines []textLine, whole bool) (Source, error) {
	s := Source{Whole: whole}
	priced := 0
	for _, line := range lines {
		for _, day := range fullDay.FindAllString(line.text, -1) {
			if t, err := readDay(day, MonthDay, dayOptions{}); err == nil && t.After(s.Last) {
				s.Last = t
			}
		}
		cells := listed(line.text, whole)
		if cells[0] == "" {
			if endsWithAmount.MatchString(" "+line.text) || whole && endsMarked(line.text) {
				s.omit(OmittedUndated, strings.Join(strings.Fields(line.text), " "))
			}
			continue
		}
		if cells[2] != "" {
			priced++
		}
		s.Lines = append(s.Lines, SourceLine{Number: line.number, Raw: line.text, Cells: cells})
	}
	if priced*2 <= len(s.Lines) {
		return Source{}, ErrKind
	}
	return s, nil
}
