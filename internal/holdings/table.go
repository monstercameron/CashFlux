// SPDX-License-Identifier: MIT

package holdings

import (
	"cmp"
	"encoding/csv"
	"errors"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/plainname"
	"github.com/monstercameron/CashFlux/internal/quantity"
)

// MaxLines is how many lines a table may have. Twenty years of daily values are about 5,000.
const MaxLines = 20_000

var (
	// ErrEmpty means that a text has no table in it.
	ErrEmpty = errors.New("holdings: there is no table")
	// ErrTooLong means that a table has more than MaxLines lines.
	ErrTooLong = errors.New("holdings: the table is too long")
	// ErrDuplicateDay means that an index table contains the same date more than once.
	ErrDuplicateDay = errors.New("holdings: duplicate date in index table")
)

// Decimal separators of a table.
const (
	Point = "."
	Comma = ","
)

// Orders of the numbers in a date such as 5/1/2026.
const (
	DayFirst   = "day"
	MonthFirst = "month"
)

// line is a line of a table and where it stands in the text, counted from 1.
type line struct {
	number int
	cells  []string
}

// cell returns a cell, and nothing when the line is shorter.
func (l line) cell(column int) string {
	if column < 0 || column >= len(l.cells) {
		return ""
	}
	return plainname.Clean(l.cells[column])
}

// readTable splits a text into lines and cells. What separates the cells is what most lines have; a
// semicolon comes before a comma, because then the comma belongs to the numbers.
func readTable(text string) ([]line, error) {
	text = strings.TrimPrefix(text, "\ufeff")
	if strings.TrimSpace(text) == "" {
		return nil, ErrEmpty
	}
	reader := csv.NewReader(strings.NewReader(text))
	reader.Comma = separatorOf(text)
	reader.FieldsPerRecord = -1
	reader.LazyQuotes = true
	var lines []line
	for {
		cells, err := reader.Read()
		if cells == nil {
			break
		}
		if err != nil {
			return nil, errors.Join(ErrEmpty, err)
		}
		for i := range cells {
			cells[i] = strings.TrimSpace(cells[i])
		}
		if strings.Join(cells, "") == "" {
			continue
		}
		number, _ := reader.FieldPos(0)
		if lines = append(lines, line{number, cells}); len(lines) > MaxLines {
			return nil, ErrTooLong
		}
	}
	if len(lines) == 0 {
		return nil, ErrEmpty
	}
	return lines, nil
}

func separatorOf(text string) rune {
	for _, separator := range []rune{'\t', ';', '|'} {
		with, all := 0, 0
		for row := range strings.Lines(text) {
			if strings.TrimSpace(row) == "" {
				continue
			}
			all++
			if strings.ContainsRune(row, separator) {
				with++
			}
		}
		if 2*with > all {
			return separator
		}
	}
	return ','
}

// blanks are the ways a file says that it does not know a number.
var blanks = []string{"", "-", "--", "\u2013", "\u2014", "n/a", "na", "n.a.", "none", "null", "unknown", "not available"}

func isBlank(text string) bool { return slices.Contains(blanks, strings.ToLower(text)) }

// digitsOf takes away what stands around a number: a currency, a sign, parentheses. What is left
// begins and ends with a digit or a separator. It is false when that is not a number.
func digitsOf(text string) (digits string, negative, ok bool) {
	text = strings.TrimSpace(text)
	if inner, found := strings.CutPrefix(text, "("); found {
		if text, found = strings.CutSuffix(inner, ")"); !found {
			return "", false, false
		}
		negative = true
	}
	letters := 0
	around := func(r rune) bool {
		if unicode.IsLetter(r) {
			letters++
		}
		return unicode.IsLetter(r) || unicode.Is(unicode.Sc, r) || unicode.IsSpace(r)
	}
	strip := func() { text = strings.TrimFunc(text, around) }
	strip()
	for _, sign := range []string{"-", "\u2212", "+"} {
		before, found := strings.CutPrefix(text, sign)
		if !found {
			before, found = strings.CutSuffix(text, sign)
		}
		if found {
			if negative {
				return "", false, false
			}
			text, negative = before, sign != "+"
			break
		}
	}
	strip()
	first := strings.IndexFunc(text, unicode.IsDigit)
	if first < 0 || letters > 3 { // a currency code has three letters
		return "", false, false
	}
	for _, r := range text {
		if (r < '0' || r > '9') && !strings.ContainsRune(".,' \u00a0\u202f\u2019", r) {
			return "", false, false
		}
	}
	return text, negative, true
}

// separatorsOf works out from all numbers of a table whether they are written 1,234.50 or 1.234,50.
// It returns nothing when they do not say, as with 1,234 alone, or contradict each other.
func separatorsOf(numbers []string) string {
	votes, unclear := map[string]bool{}, false
	for _, text := range numbers {
		digits, _, ok := digitsOf(text)
		if !ok {
			continue
		}
		if says := decimalOf(digits); says != "" {
			votes[says] = true
		} else if strings.ContainsAny(digits, ".,") {
			unclear = true
		}
	}
	switch {
	case votes[Point] && votes[Comma]:
		return ""
	case votes[Comma]:
		return Comma
	case votes[Point] || !unclear:
		return Point
	default:
		return ""
	}
}

// decimalOf returns the decimal separator one number proves.
func decimalOf(digits string) string {
	point, comma := strings.LastIndex(digits, Point), strings.LastIndex(digits, Comma)
	switch {
	case point < 0 && comma < 0:
		return ""
	case point >= 0 && comma >= 0:
		if point > comma {
			return Point
		}
		return Comma
	}
	this, other, at := Point, Comma, point
	if comma >= 0 {
		this, other, at = Comma, Point, comma
	}
	before, after := digits[:at], digits[at+1:]
	switch {
	case strings.Contains(before, this):
		return other // it is there twice, so it separates thousands
	case strings.ContainsFunc(after, func(r rune) bool { return !unicode.IsDigit(r) }):
		return ""
	case len(after) != 3, len(before) > 3, before == "", before[0] == '0':
		return this
	default:
		return ""
	}
}

// numberOf reads a number, to the nearest hundred-millionth. decimal is the separator of the table;
// without one only numbers that can be read in one way are read. known is false for a blank.
func numberOf(text, decimal string) (number quantity.Decimal, known, ok bool) {
	if isBlank(strings.TrimSpace(text)) {
		return 0, false, true
	}
	digits, negative, ok := digitsOf(text)
	if !ok {
		return 0, false, false
	}
	if decimal == "" {
		if decimal = decimalOf(digits); decimal == "" && strings.ContainsAny(digits, ".,") {
			return 0, false, false
		}
		decimal = cmp.Or(decimal, Point)
	}
	whole, fraction, _ := strings.Cut(digits, decimal)
	groups, ok := splitWholeGroups(whole)
	if !ok {
		return 0, false, false
	}
	for i, group := range groups {
		if len(groups) > 1 && (len(group) > 3 || i == 0 && group[0] == '0' || i == len(groups)-1 && len(group) != 3 || i > 0 && len(group) < 2) {
			return 0, false, false
		}
	}
	if strings.ContainsFunc(fraction, func(r rune) bool { return !unicode.IsDigit(r) }) {
		return 0, false, false
	}
	plain := strings.Join(groups, "") + "." + fraction
	if negative {
		plain = "-" + plain
	}
	number, err := quantity.Nearest(plain)
	return number, err == nil, err == nil
}

// splitWholeGroups splits a whole-number string on single group separators, refusing leading,
// trailing, or consecutive separators such as "1 ,234", "1  234", or "1, 234".
func splitWholeGroups(whole string) ([]string, bool) {
	if whole == "" {
		return nil, true
	}
	first, _ := utf8.DecodeRuneInString(whole)
	last, _ := utf8.DecodeLastRuneInString(whole)
	if !unicode.IsDigit(first) || !unicode.IsDigit(last) {
		return nil, false
	}
	var groups []string
	start := 0
	for i, r := range whole {
		if !unicode.IsDigit(r) {
			if i == start {
				return nil, false
			}
			groups = append(groups, whole[start:i])
			start = i + utf8.RuneLen(r)
		}
	}
	return append(groups, whole[start:]), true
}

// written are the dates that can only be read in one way.
var written = []string{
	"2006-1-2", "2006/1/2", "2006.1.2", "20060102", "2.1.2006",
	"Jan 2, 2006", "Jan 2 2006", "January 2, 2006", "2 Jan 2006", "2-Jan-2006", "2 January 2006",
}

// dateOf reads a date. order is DayFirst or MonthFirst and only matters for dates such as 5/1/2026.
func dateOf(text, order string) (time.Time, bool) {
	text = strings.TrimSpace(text)
	if day, _, found := strings.Cut(text, "T"); found && len(day) == len(time.DateOnly) {
		text = day
	} else if day, clock, found := strings.Cut(text, " "); found && strings.Contains(clock, ":") && !strings.ContainsAny(day, "abcdefghijklmnopqrstuvwxyz") {
		text = day
	}
	layouts := written
	switch order {
	case DayFirst:
		layouts = append(slices.Clone(written), "2/1/2006", "2-1-2006")
	case MonthFirst:
		layouts = append(slices.Clone(written), "1/2/2006", "1-2-2006")
	}
	for _, layout := range layouts {
		if day, err := time.Parse(layout, text); err == nil && !dateutil.Mistyped(day) {
			return dateutil.CalendarDayUTC(day), true
		}
	}
	return time.Time{}, false
}

// orderOf works out from all dates of a table whether the day or the month stands first. It returns
// nothing when both fit, or neither fits all of them.
func orderOf(dates []string) string {
	day, month, either := false, false, false
	for _, text := range dates {
		if _, clear := dateOf(text, ""); clear {
			continue
		}
		_, asDay := dateOf(text, DayFirst)
		_, asMonth := dateOf(text, MonthFirst)
		first, second := numbersIn(text)
		switch {
		case asDay && asMonth:
			either = either || first != second // 5/5/2026 is the same day both ways
		case asDay:
			day = true
		case asMonth:
			month = true
		}
	}
	switch {
	case day && month:
		return ""
	case day:
		return DayFirst
	case month || !either:
		return MonthFirst
	default:
		return ""
	}
}

// numbersIn returns the first two numbers of a date.
func numbersIn(text string) (first, second string) {
	parts := strings.FieldsFunc(text, func(r rune) bool { return !unicode.IsDigit(r) })
	if len(parts) < 2 {
		return "", ""
	}
	return strings.TrimLeft(parts[0], "0"), strings.TrimLeft(parts[1], "0")
}

// heading brings a column name into one form: small letters, single spaces, no punctuation.
func heading(text string) string {
	text = strings.Map(func(r rune) rune {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			return unicode.ToLower(r)
		}
		return ' '
	}, text)
	return strings.Join(strings.Fields(text), " ")
}
