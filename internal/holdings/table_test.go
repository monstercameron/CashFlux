// SPDX-License-Identifier: MIT

package holdings

import (
	"errors"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestNumbers(t *testing.T) {
	for _, c := range []struct{ text, decimal, want string }{
		{"293.50", Point, "293.5"},
		{"293,50", Comma, "293.5"}, // #623: used to become 29350
		{"19,6", Comma, "19.6"},
		{"$1,234.56", Point, "1234.56"},
		{"1.234,56 €", Comma, "1234.56"},
		{"1'234.50 CHF", Point, "1234.5"},
		{"1\u202f234,5", Comma, "1234.5"},
		{"12,34,567.5", Point, "1234567.5"},
		{"(12.50)", Point, "-12.5"},
		{"-$12.50", Point, "-12.5"},
		{"$-12.50", Point, "-12.5"},
		{"12.50-", Point, "-12.5"},
		{"+3", Point, "3"},
		{".5", Point, "0.5"},
		{"0.123456789012", Point, "0.12345679"},
	} {
		got, known, ok := numberOf(c.text, c.decimal)
		if !ok || !known || got.String() != c.want {
			t.Errorf("%q: %s, %v, %v; want %s", c.text, got, known, ok, c.want)
		}
	}
	for _, text := range []string{"", "n/a", "--", "N/A", "\u2014"} {
		if _, known, ok := numberOf(text, Point); known || !ok {
			t.Errorf("%q is %v, %v; want unknown", text, known, ok)
		}
	}
	for _, text := range []string{"abc", "1.2.3", "1,23", "12-18-2026", "1.5E+08", "(5", "(-5)", "1234,567.0", "10 shares", "1.234,5", "0,125", "-0,500", "01,234", "1,2 34", "1.2 34", "1  234", "1, 234.50", "1 ,234"} {
		if got, _, ok := numberOf(text, Point); ok {
			t.Errorf("%q was read as %s", text, got)
		}
	}
	if got := separatorsOf([]string{"1,2 34", "1,234"}); got != "" {
		t.Errorf("separatorsOf([1,2 34, 1,234]) = %q, want empty (unclear)", got)
	}
}

func TestSeparators(t *testing.T) {
	for _, c := range []struct {
		numbers string
		want    string
	}{
		{"1,234.50", Point},
		{"1.234,50", Comma},
		{"1,234 293.50", Point},
		{"1.234 293,50", Comma},
		{"1,234", ""},
		{"1.234", ""},
		{"1,234,567", Point},
		{"1.234.567", Comma},
		{"0.125", Point},
		{"1234.567", Point},
		{"12 15", Point},
		{"1.5 1,5", ""},
		{"n/a abc", Point},
	} {
		if got := separatorsOf(strings.Fields(c.numbers)); got != c.want {
			t.Errorf("%s: %q, want %q", c.numbers, got, c.want)
		}
	}
}

func TestDates(t *testing.T) {
	want := day(2026, 1, 5)
	for _, text := range []string{"2026-01-05", "2026/1/5", "20260105", "5.1.2026", "Jan 5, 2026", "5 Jan 2026", "05-Jan-2026", "2026-01-05T16:00:00Z", "2026-01-05 16:00"} {
		if got, ok := dateOf(text, ""); !ok || !got.Equal(want) {
			t.Errorf("%q: %v, %v", text, got, ok)
		}
	}
	if got, ok := dateOf("5/1/2026", DayFirst); !ok || !got.Equal(want) {
		t.Errorf("day first: %v, %v", got, ok)
	}
	if got, ok := dateOf("1/5/2026", MonthFirst); !ok || !got.Equal(want) {
		t.Errorf("month first: %v, %v", got, ok)
	}
	for _, text := range []string{"", "2026-01", "5/1/2026", "03/04/05", "2026-02-30", "Total"} {
		if got, ok := dateOf(text, ""); ok {
			t.Errorf("%q was read as %v", text, got)
		}
	}
	// One order for the whole file (#627).
	for dates, order := range map[string]string{
		"05/01/2026 13/01/2026": DayFirst,
		"01/05/2026 01/13/2026": MonthFirst,
		"05/01/2026 06/01/2026": "",
		"13/01/2026 01/13/2026": "",
		"05/05/2026":            MonthFirst,
		"2026-01-05":            MonthFirst,
	} {
		if got := orderOf(strings.Fields(dates)); got != order {
			t.Errorf("%s: %q, want %q", dates, got, order)
		}
	}
}

func TestTable(t *testing.T) {
	for text, want := range map[string][]string{
		"\ufeffa,b\n\n,,\n1,2":         {"a", "b"},
		"a\tb,c\n1\t2":                 {"a", "b,c"},
		"a;b\n1,5;2,5":                 {"a", "b"},
		"\"Fund, large\",\"5\"\n1; ,2": {"Fund, large", "5"},
	} {
		lines, err := readTable(text)
		if err != nil || len(lines) != 2 || !slices.Equal(lines[0].cells, want) {
			t.Errorf("%q: %+v, %v", text, lines, err)
		}
	}
	if lines, _ := readTable("a,b\n\n1,2"); lines[1].number != 3 {
		t.Errorf("the second line is %d, want 3", lines[1].number)
	}
	for _, text := range []string{"", " \n ", ",,\n,,"} {
		if _, err := readTable(text); !errors.Is(err, ErrEmpty) {
			t.Errorf("%q: %v", text, err)
		}
	}
	if _, err := readTable(strings.Repeat("1,2\n", MaxLines+1)); !errors.Is(err, ErrTooLong) {
		t.Errorf("a long table: %v", err)
	}
}

// Without a separator for the whole table, only what can be read in one way is read.
func TestNumbersAlone(t *testing.T) {
	for text, want := range map[string]string{"1.234,5": "1234.5", "1,234.5": "1234.5", "15": "15", "0.5": "0.5", "1,234,567": "1234567", "1,234": "", "1.234": ""} {
		got, _, ok := numberOf(text, "")
		if ok != (want != "") || ok && got.String() != want {
			t.Errorf("%q: %s, %v; want %q", text, got, ok, want)
		}
	}
}

func TestReadIndex(t *testing.T) {
	for name, c := range map[string]struct {
		text   string
		points string
		unread []int
	}{
		"names":             {"Date,Close\n2026-01-02,4700.50\n2026-02-02,\"4,800\"\n", "2026-01-02 4700.5, 2026-02-02 4800", nil},
		"adjusted":          {"Date,Open,High,Low,Close,Adj Close,Volume\n2026-01-02,1,2,3,4,5,6\n", "2026-01-02 5", nil},
		"no names":          {"2026-02-02,2\n2026-01-02,1\n2026-02-03,3\n", "2026-01-02 1, 2026-02-02 2, 2026-02-03 3", nil},
		"spaces":            {"2026-01-02 4700.50\nJan 5, 2026   4800\n", "2026-01-02 4700.5", []int{2}},
		"only spaces":       {"2026-01-02 4700.50\n5 Jan 2026   4800\n", "2026-01-02 4700.5, 2026-01-05 4800", nil},
		"lines around it":   {"Date,Close\nSource: somebody\n2026-01-02,100\n2026-01-03,n/a\n2026-01-04,0\n", "2026-01-02 100", []int{2, 4, 5}},
		"day first":         {"13/01/2026,1.5\n05/01/2026,2.5\n", "2026-01-05 2.5, 2026-01-13 1.5", nil},
		"which comes first": {"05/01/2026,1.5\n06/01/2026,2.5\n", "", []int{1, 2}},
		"a thousand":        {"2026-01-02;5.870\n", "", []int{1}},
		"which column":      {"2026-01-02,1,2\n", "", []int{1}},
	} {
		got, err := ReadIndex(" Index ", c.text)
		var points []string
		for _, point := range got.Index.Points {
			points = append(points, point.Day.Format(time.DateOnly)+" "+point.Value.String())
		}
		if err != nil || strings.Join(points, ", ") != c.points || !slices.Equal(got.Unread, c.unread) || got.Index.Name != "Index" {
			t.Errorf("%s: %+v, %v", name, got, err)
		}
	}
	if _, err := ReadIndex("x", ""); !errors.Is(err, ErrEmpty) {
		t.Errorf("an empty text: %v", err)
	}
	if _, err := ReadIndex("dup", "2026-02-02,2\n2026-01-02,1\n2026-02-02,3\n"); !errors.Is(err, ErrDuplicateDay) {
		t.Errorf("duplicate date: got %v, want ErrDuplicateDay", err)
	}
}
