// SPDX-License-Identifier: MIT

package holdings

import (
	"fmt"
	"slices"
	"strings"
	"time"
)

// IndexReading is what a table of days and values says.
type IndexReading struct {
	Index Index
	// Unread are the numbers of the lines that have neither a day with a value above zero nor titles.
	Unread []int
}

// closes are the names of the column with the value, best first. The adjusted one counts dividends,
// as the worth of an account does.
var closes = []string{"adj close", "adjusted close", "close", "closing price", "closing value", "close last", "last", "value", "index", "index value", "nav", "price"}

// ReadIndex reads a table with a day and a value on each line, separated like a list or by spaces.
// A duplicate date returns ErrDuplicateDay. A date that can be read with the day first as well as
// with the month first is not read, unless the others of the table show which it is.
func ReadIndex(name, text string) (IndexReading, error) {
	lines, err := readTable(text)
	if err != nil {
		return IndexReading{}, err
	}
	for i, l := range lines {
		if at := strings.LastIndexAny(l.cells[0], " \t"); len(l.cells) == 1 && at > 0 {
			lines[i].cells = []string{strings.TrimSpace(l.cells[0][:at]), l.cells[0][at+1:]}
		}
	}
	date, value, titles := indexColumns(lines)
	var dates, values []string
	for _, l := range lines {
		dates, values = append(dates, l.cell(date)), append(values, l.cell(value))
	}
	order, decimal := orderOf(dates), separatorsOf(values)
	reading, days := IndexReading{Index: Index{Name: strings.TrimSpace(name)}}, map[time.Time]IndexPoint{}
	for i, l := range lines {
		day, isDay := dateOf(l.cell(date), order)
		number, known, ok := numberOf(l.cell(value), decimal)
		if isDay && ok && known && number > 0 {
			if _, dup := days[day]; dup {
				return IndexReading{}, fmt.Errorf("%w: %s (line %d)", ErrDuplicateDay, day.Format(time.DateOnly), l.number)
			}
			days[day] = IndexPoint{Day: day, Value: number}
		} else if i > 0 || !titles {
			reading.Unread = append(reading.Unread, l.number)
		}
	}
	for _, point := range days {
		reading.Index.Points = append(reading.Index.Points, point)
	}
	slices.SortFunc(reading.Index.Points, func(a, b IndexPoint) int { return a.Day.Compare(b.Day) })
	return reading, nil
}

// indexColumns finds the columns with the day and the value. They go by their titles when the first
// line has some, otherwise the table has to have just the two. value is -1 when it cannot be told.
func indexColumns(lines []line) (date, value int, titles bool) {
	names := make([]string, len(lines[0].cells))
	for i, cell := range lines[0].cells {
		names[i] = heading(cell)
		_, isDate := dateOf(cell, DayFirst)
		_, isDate2 := dateOf(cell, MonthFirst)
		titles = titles || cell != "" && !isDate && !isDate2 && !strings.ContainsAny(cell, "0123456789")
	}
	date = max(0, slices.IndexFunc(names, func(name string) bool { return name == "date" || name == "day" || name == "observation date" }))
	for _, name := range closes {
		if value = slices.Index(names, name); value >= 0 && value != date {
			return date, value, titles
		}
	}
	for _, l := range lines {
		if len(l.cells) > 2 {
			return date, -1, titles
		}
	}
	return date, 1 - min(date, 1), titles
}
