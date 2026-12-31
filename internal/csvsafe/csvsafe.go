// SPDX-License-Identifier: MIT

// Package csvsafe writes CSV files that a spreadsheet shows as they are meant, also with untrusted text in them.
package csvsafe

import (
	"bytes"
	"encoding/csv"
	"strings"
	"unicode"
)

// Mark is the byte order mark. Excel takes the letters of a file without it for those of an old alphabet,
// and shows "Categoría" as "CategorÃ­a".
const Mark = "\ufeff"

// File writes a table as a file for a spreadsheet. Whoever fills the rows guards the text in them.
func File(rows [][]string) ([]byte, error) {
	out := bytes.NewBufferString(Mark)
	if err := csv.NewWriter(out).WriteAll(rows); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}

// NeedsGuard reports whether a CSV text cell may be interpreted by spreadsheet
// applications as a formula: a direct leading trigger (=, +, -, @, tab, CR, LF),
// leading whitespace, control characters, or UTF-8 BOM before a trigger, or an
// embedded CR or LF followed (after optional whitespace, control chars, or BOM) by =, +, -, or @.
// A cell that already begins with a single quote is treated as literal text.
func NeedsGuard(value string) bool {
	if value == "" || value[0] == '\'' {
		return false
	}
	if isDirectTrigger(value[0]) {
		return true
	}
	trimmed := strings.TrimLeftFunc(value, isLeadingIgnore)
	if trimmed != value && trimmed != "" && isDirectTrigger(trimmed[0]) {
		return true
	}
	for rest := value; ; {
		idx := strings.IndexAny(rest, "\r\n")
		if idx < 0 {
			return false
		}
		rest = rest[idx+1:]
		after := strings.TrimLeftFunc(rest, func(r rune) bool {
			return r == '\t' || isLeadingIgnore(r)
		})
		if after != "" && strings.ContainsRune("=+-@", rune(after[0])) {
			return true
		}
	}
}

func isDirectTrigger(b byte) bool {
	return b == '=' || b == '+' || b == '-' || b == '@' || b == '\t' || b == '\r' || b == '\n'
}

func isLeadingIgnore(r rune) bool {
	if r == '\t' || r == '\r' || r == '\n' {
		return false
	}
	return r == '\ufeff' || unicode.IsSpace(r) || unicode.IsControl(r)
}

// Guard prefixes formula-leading text with a single quote so spreadsheets treat
// the cell as text. Other values are returned unchanged.
func Guard(value string) string {
	if NeedsGuard(value) {
		return "'" + value
	}
	// Double an existing leading quote so Restore can distinguish an original
	// quote from the guard added above, without changing the text on round trip.
	if strings.HasPrefix(value, "'") {
		return "'" + value
	}
	return value
}

// Cell is Guard for a cell of a table that can hold a number as well as text. A number with a sign, such as
// "-4.50" or "+$1,300", is no formula and stays a number.
func Cell(value string) string {
	if NeedsGuard(value) && signedNumber(value) {
		return value
	}
	return Guard(value)
}

// signedNumber reports whether a sign is followed by digits, and else only by what stands in amounts.
func signedNumber(value string) bool {
	return strings.ContainsAny(value[:1], "+-") && strings.ContainsAny(value, "0123456789") &&
		strings.Trim(value[1:], "0123456789.,% $€£¥") == ""
}

// Restore removes the guard added by Guard. Call it only for rows explicitly
// marked as CashFlux exports; arbitrary CSV input must retain its original text.
func Restore(value string) string {
	if strings.HasPrefix(value, "''") {
		return value[1:]
	}
	if len(value) > 1 && value[0] == '\'' && NeedsGuard(value[1:]) {
		return value[1:]
	}
	return value
}
