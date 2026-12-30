// SPDX-License-Identifier: MIT

package importtrail

import (
	"errors"
	"slices"
	"testing"
	"time"
)

func said(day int, text string, amount int64, number string) Said {
	return Said{Day: time.Date(2026, 9, day, 0, 0, 0, 0, time.UTC), Text: text, Amount: amount, BankID: number}
}

func TestContradict(t *testing.T) {
	for _, c := range []struct {
		a, b       string
		more       int
		contradict bool
	}{
		{"RENT MARKET ST", "Rent  Market St.", 0, false},
		{"SQ *COFFEE", "sq coffee", 0, false},
		{"RENT", "RENT MARKET ST", 2, false},
		{"", "RENT", 1, false},
		{"CHECK 12", "CHECK 123", 1, true},
		{"COFFEE", "TEA", 1, true},
		{"COFFEE COFFEE", "COFFEE BAR", 1, true},
		// The name was cut off in the middle of a word.
		{"SHOP 5 ON THE CORNER OF MARKET S", "SHOP 5 ON THE CORNER OF MARKET STREET", 1, false},
	} {
		for _, pair := range [][2]string{{c.a, c.b}, {c.b, c.a}} {
			more, contradict := Contradict(pair[0], pair[1])
			if contradict != c.contradict || !contradict && more != c.more {
				t.Errorf("%q and %q: %d more, contradict %v", pair[0], pair[1], more, contradict)
			}
		}
	}
}

func TestOutcome(t *testing.T) {
	amount := int64(-900)
	day := said(3, "", 0, "").Day
	for name, c := range map[string]struct {
		Outcome
		live, booked, want bool
	}{
		"added":                    {Outcome{TransactionID: "a"}, true, true, true},
		"taken back":               {Outcome{TransactionID: "a"}, false, true, false},
		"taken back, but kept":     {Outcome{TransactionID: "a", Kept: true}, false, true, true},
		"was there, taken back":    {Outcome{TransactionID: "a"}, false, false, true},
		"it is no transaction":     {Outcome{}, true, true, false},
		"nothing, and not a new 1": {Outcome{}, false, false, false},
	} {
		if got := c.Stands(c.live, c.booked); got != c.want {
			t.Errorf("%s: %v", name, got)
		}
	}
	file := said(1, "RENT", -900, "")
	if got := (Outcome{Day: day, Text: "Rent", Amount: &amount, File: &file, BankID: "7"}).Says(); len(got) != 2 || got[0] != file || got[1].BankID != "7" || got[1].Day != day {
		t.Errorf("got %+v", got)
	}
	if got := (Outcome{Text: "???"}).Says(); len(got) != 0 {
		t.Errorf("a line that nobody could read says %+v", got)
	}
}

func line(id string, says ...Said) Line { return Line{ID: id, Says: says} }

func TestMatch(t *testing.T) {
	plain := func(int, int) (int, int) { return 0, 0 }
	for name, c := range map[string]struct {
		mine, theirs []Line
		want         []Pair
	}{
		"two payments that look the same stay two": {
			[]Line{line("", said(2, "TEA", -4, "")), line("", said(2, "TEA", -4, ""))}, []Line{line("x", said(2, "TEA", -4, "n1"))},
			[]Pair{{0, 0, true}},
		},
		"the closest text": {
			[]Line{line("", said(2, "TEA", -4, "")), line("", said(2, "TEA HOUSE", -4, ""))},
			[]Line{line("x", said(2, "TEA HOUSE CARD", -4, "")), line("y", said(2, "tea", -4, ""))},
			[]Pair{{0, 1, true}, {1, 0, false}},
		},
		"another day, amount, text or number": {
			[]Line{line("", said(2, "TEA", -4, "n1")), line("", said(3, "BUS", -1, ""))},
			[]Line{line("x", said(2, "TEA", -4, "n2")), line("y", said(2, "TEA", -5, "")), line("z", said(3, "TRAM", -1, "")), line("w", said(4, "BUS", -1, ""))}, nil,
		},
		"what a person corrected is known by both": {
			[]Line{line("", said(2, "TEA", -4, "")), line("", said(5, "RENT", -9, ""))},
			[]Line{line("x", said(1, "TE", -4, ""), said(2, "TEA", -4, "")), line("y", said(5, "RENT", -9, ""), said(5, "Rent", -9, ""))},
			[]Pair{{0, 0, true}, {1, 1, true}},
		},
	} {
		if got := Match(c.mine, c.theirs, plain); !slices.Equal(got, c.want) {
			t.Errorf("%s: got %v, want %v", name, got, c.want)
		}
	}
	// The rank goes before the text, and among equal texts the second number counts.
	got := Match([]Line{line("", said(2, "TEA", -4, ""), said(2, "TEA", -4, ""))}, []Line{line("x", said(2, "TEA", -4, "")), line("y", said(2, "TEA HOUSE", -4, "")), line("z", said(2, "TEA HOUSE", -4, ""))},
		func(_, theirs int) (int, int) { return map[int]int{0: 1}[theirs], -theirs })
	if !slices.Equal(got, []Pair{{0, 2, false}}) {
		t.Errorf("got %v", got)
	}
}

func TestFormatOf(t *testing.T) {
	csv := Written{ImportID: "a", Separator: ',', Header: []string{"Date", "Amount"}}
	again := csv
	again.ImportID, again.Header = "b", []string{"date ", "AMOUNT"}
	if FormatOf(csv) != FormatOf(again) {
		t.Error("the next file of the same kind is written another way")
	}
	seen := map[string]bool{}
	for _, w := range []Written{
		csv, {ImportID: "a", Bank: true}, {ImportID: "a", ReadBy: "S"}, {ImportID: "b", ReadBy: "S"}, {ImportID: "a", MIME: "application/pdf"}, {ImportID: "a"}, {ImportID: "b"},
		{Separator: ',', Width: 3}, {Separator: ',', Width: 4}, {Separator: '\t', Spreadsheet: true, Header: csv.Header},
	} {
		if name := FormatOf(w); seen[name] {
			t.Errorf("%+v is written like another one", w)
		} else {
			seen[name] = true
		}
	}
}

func TestTwice(t *testing.T) {
	now := func(id string) (string, error) {
		switch id {
		case "gone":
			return "", nil
		case "merged":
			return "a", nil
		}
		return id, nil
	}
	rent, tea := said(3, "RENT", -900, ""), said(5, "TEA", -4, "")
	csv := File{ID: "csv", AccountID: "x", Lines: []Line{line("a", rent), line("t1", tea), line("t2", tea)}}
	for name, c := range map[string]struct {
		files []File
		want  [][2]string
	}{
		"booked twice":           {[]File{csv, {ID: "ofx", AccountID: "x", Lines: []Line{line("b", rent)}}}, [][2]string{{"a", "b"}}},
		"in another account":     {[]File{csv, {ID: "ofx", AccountID: "y", Lines: []Line{line("b", rent)}}}, nil},
		"merged or gone by now":  {[]File{csv, {ID: "ofx", AccountID: "x", Lines: []Line{line("merged", rent), line("gone", tea)}}}, nil},
		"one file has them both": {[]File{csv, {ID: "ofx", AccountID: "x", Lines: []Line{line("t2", tea), line("t1", tea)}}}, nil},
		"corrected, so it says two things": {
			[]File{csv, {ID: "ofx", AccountID: "x", Lines: []Line{line("b", said(3, "RENT", -900, ""), said(3, "Rent", -900, ""), said(4, "Rent", -900, ""))}}}, [][2]string{{"a", "b"}},
		},
		"three files": {
			[]File{csv, {ID: "ofx", AccountID: "x", Lines: []Line{line("b", rent)}}, {ID: "pdf", AccountID: "x", Lines: []Line{line("b", rent)}}}, [][2]string{{"a", "b"}},
		},
	} {
		if got, err := Twice(c.files, now); err != nil || !slices.Equal(got, c.want) {
			t.Errorf("%s: got %v, %v", name, got, err)
		}
	}
	failed := errors.New("failed")
	if _, err := Twice([]File{csv}, func(string) (string, error) { return "", failed }); !errors.Is(err, failed) {
		t.Errorf("got %v", err)
	}
}
