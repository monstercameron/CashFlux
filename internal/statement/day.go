// SPDX-License-Identifier: MIT

package statement

import (
	"errors"
	"strconv"
	"strings"
	"time"
)

// ErrDay reports a text that is not a day, or not one in the order that was asked for.
var ErrDay = errors.New("statement: not a day")

// dayOptions are what else a file says about its days.
type dayOptions struct {
	// serial allows the number of a day, as spreadsheets store it.
	serial bool
	// from1904: such numbers count from January 1, 1904.
	from1904 bool
	// last is the latest day in the file that is written with its year, and lastDayFirst that day when the
	// file is read with the day first, or zero where it is the same. A day without a year is the last one
	// before it. Without either, days without a year are refused.
	last, lastDayFirst time.Time
}

// end is the latest day of the file in an order.
func (o dayOptions) end(order DateOrder) time.Time {
	if order == DayMonth && !o.lastDayFirst.IsZero() {
		return o.lastDayFirst
	}
	return o.last
}

// days1904 is how many days lie between the two days that a spreadsheet can count from.
const days1904 = 1462

var writtenDays = []string{
	"2 Jan 2006", "2-Jan-2006", "2-Jan-06", "2 Jan 06", "Jan 2, 2006", "Jan 2 2006", "January 2, 2006", "2 January 2006", "2/Jan/2006",
	"Mon, 2 Jan 2006", "Mon, Jan 2, 2006", "Monday, January 2, 2006",
}

// readDay reads a day as banks write it. Numbers with the year in front, with dots, or with one part
// above 12 can be read one way only; the others follow order.
func readDay(s string, order DateOrder, o dayOptions) (time.Time, error) {
	s = withoutTime(strings.TrimSpace(s))
	if parts, separator := numbers(s); parts != nil {
		return numericDay(parts, separator, order, o)
	}
	whole := s
	if o.serial {
		whole, _, _ = strings.Cut(s, ".") // The rest is the time of the day.
	}
	if n, err := strconv.Atoi(whole); err == nil {
		if len(whole) == 8 {
			return valid(n/10000, n/100%100, n%100)
		}
		if o.from1904 {
			n += days1904
		}
		switch {
		case o.serial && n > 20000 && n < 80000: // 1954 to 2119
			return time.Date(1899, 12, 30+n, 0, 0, 0, 0, time.UTC), nil
		}
		return time.Time{}, ErrDay
	}
	s = strings.ReplaceAll(s, ".", "")
	for _, layout := range writtenDays {
		if day, err := time.Parse(layout, s); err == nil {
			return valid(day.Year(), int(day.Month()), day.Day())
		}
	}
	for _, layout := range []string{"Jan 2", "2 Jan", "January 2", "2 January"} {
		if day, err := time.Parse(layout, s); err == nil {
			return latest(int(day.Month()), day.Day(), o.end(order))
		}
	}
	return time.Time{}, ErrDay
}

// withoutTime cuts off the time in "2026-12-03T10:15:00Z" and "12/03/2026 10:15 AM".
func withoutTime(s string) string {
	if day, clock, ok := strings.Cut(s, "T"); ok && len(day) == 10 && strings.Contains(clock, ":") {
		return day
	}
	if day, clock, ok := strings.Cut(s, " "); ok && strings.Contains(clock, ":") && len(day) >= 8 {
		return day
	}
	return strings.TrimRight(s, ".,")
}

// numbers splits "12/03/2026" and "12/03" into their numbers, or returns nil for anything else.
func numbers(s string) ([]string, byte) {
	at := strings.IndexAny(s, "/-.")
	if at <= 0 {
		return nil, 0
	}
	parts := strings.Split(s, s[at:at+1])
	if len(parts) != 3 && (len(parts) != 2 || s[at] == '.') {
		return nil, 0
	}
	for i, part := range parts {
		if part == "" || strings.Trim(part, "0123456789") != "" || len(part) > 2 && !(len(part) == 4 && len(parts) == 3 && (i == 0 || i == 2)) {
			return nil, 0
		}
	}
	return parts, s[at]
}

func numericDay(parts []string, separator byte, order DateOrder, o dayOptions) (time.Time, error) {
	n := make([]int, len(parts))
	for i, part := range parts {
		n[i], _ = strconv.Atoi(part)
	}
	if len(parts[0]) == 4 {
		return valid(n[0], n[1], n[2])
	}
	month, day := n[0], n[1]
	if order == DayMonth || separator == '.' {
		month, day = day, month
	}
	if len(parts) == 2 {
		return latest(month, day, o.end(order))
	}
	year := n[2]
	if len(parts[2]) != 4 {
		year += 2000
	}
	return valid(year, month, day)
}

func valid(year, month, day int) (time.Time, error) {
	t := time.Date(year, time.Month(month), day, 0, 0, 0, 0, time.UTC)
	if year < 1950 || year > 2150 || int(t.Month()) != month || t.Day() != day {
		return time.Time{}, ErrDay
	}
	return t, nil
}

func latest(month, day int, last time.Time) (time.Time, error) {
	if last.IsZero() {
		return time.Time{}, ErrDay
	}
	// February 29 may be up to eight years back.
	for year := last.Year(); year > last.Year()-9; year-- {
		if t, err := valid(year, month, day); err == nil && !t.After(last) {
			return t, nil
		}
	}
	return time.Time{}, ErrDay
}

// readsBothWays reports whether a day is another one when day and month change places.
func readsBothWays(s string, o dayOptions) bool {
	a, errA := readDay(s, MonthDay, o)
	b, errB := readDay(s, DayMonth, o)
	return errA == nil && errB == nil && !a.Equal(b)
}
