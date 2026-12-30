// SPDX-License-Identifier: MIT

package artifacts

import (
	"errors"
	"reflect"
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
)

func TestParseCSV(t *testing.T) {
	cols, rows, err := ParseCSV([]byte("date,amount,note\n2026-06-01,12.50,coffee\n2026-06-02,3\n"))
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	if !reflect.DeepEqual(cols, []string{"date", "amount", "note"}) {
		t.Errorf("cols = %v", cols)
	}
	if len(rows) != 2 {
		t.Fatalf("rows = %d, want 2", len(rows))
	}
	// Ragged row is padded to header width.
	if !reflect.DeepEqual(rows[1], []string{"2026-06-02", "3", ""}) {
		t.Errorf("ragged row = %v", rows[1])
	}
	if _, _, err := ParseCSV(nil); err == nil {
		t.Error("empty csv should error")
	}
}

// TestParseCSVKeepsEverything fails when a table loses something of its file (#606).
func TestParseCSVKeepsEverything(t *testing.T) {
	for name, c := range map[string]struct {
		file    string
		columns []string
		rows    [][]string
	}{
		"more cells than headings": {"Month,Revenue\nJan,1012,658\n", []string{"Month", "Revenue", ""}, [][]string{{"Jan", "1012", "658"}}},
		"spaces around cells":      {"a,b\n x , y\n", []string{"a", "b"}, [][]string{{" x ", " y"}}},
		"semicolons":               {"Monat;Umsatz\r\nJan;1012,65\r\nFeb;3,5\r\n", []string{"Monat", "Umsatz"}, [][]string{{"Jan", "1012,65"}, {"Feb", "3,5"}}},
		"tabs":                     {"a\tb\n1, 2\t3\n", []string{"a", "b"}, [][]string{{"1, 2", "3"}}},
		"a byte order mark":        {"\ufeffMonth,Revenue\nJan,1\n", []string{"Month", "Revenue"}, [][]string{{"Jan", "1"}}},
		"UTF-16":                   {"\xff\xfea\x00,\x00b\x00", []string{"a", "b"}, nil},
		"a stray NUL":              {"Month,Revenue\nJan\x00,1012\nFeb,658\n", []string{"Month", "Revenue"}, [][]string{{"Jan", "1012"}, {"Feb", "658"}}},
		"one column":               {"Name\nAnn\n", []string{"Name"}, [][]string{{"Ann"}}},
		"a quote in the middle":    {"a,b\n5\" pipe,2\n", []string{"a", "b"}, [][]string{{"5\" pipe", "2"}}},
	} {
		columns, rows, err := ParseCSV([]byte(c.file))
		if err != nil || !reflect.DeepEqual(columns, c.columns) || len(rows) != len(c.rows) || len(rows) > 0 && !reflect.DeepEqual(rows, c.rows) {
			t.Errorf("%s: got %q %q %v, want %q %q", name, columns, rows, err, c.columns, c.rows)
		}
	}
	for _, file := range []string{"", " \n\n", "a\x00b,c"} {
		if _, _, err := ParseCSV([]byte(file)); !errors.Is(err, ErrNotTable) {
			t.Errorf("%q: got %v", file, err)
		}
	}
}

// FuzzParseCSV checks that nothing breaks the reader and that every row has a cell for each heading.
func FuzzParseCSV(f *testing.F) {
	for _, seed := range []string{"a,b\n1,2,3\n", "a;b\n\"x\ny\";2", "\ufeffx|y\n1|2", "\"", "a\r\n\r\nb"} {
		f.Add([]byte(seed))
	}
	f.Fuzz(func(t *testing.T, data []byte) {
		columns, rows, err := ParseCSV(data)
		if err != nil {
			return
		}
		for _, row := range rows {
			if len(row) != len(columns) {
				t.Fatalf("a row has %d cells and there are %d headings", len(row), len(columns))
			}
		}
	})
}

func TestDataURL(t *testing.T) {
	if got := DataURL("image/png", []byte("hi")); got != "data:image/png;base64,aGk=" {
		t.Errorf("DataURL = %q", got)
	}
	if got := DataURL("", []byte{}); got != "data:application/octet-stream;base64," {
		t.Errorf("default mime = %q", got)
	}
}

func TestSizeAndHuman(t *testing.T) {
	a := domain.Artifact{Bytes: []byte("abcd"), Columns: []string{"x"}, Rows: [][]string{{"yy"}}}
	if Size(a) != 7 { // 4 + 1 + 2
		t.Errorf("Size = %d, want 7", Size(a))
	}
	cases := map[int]string{500: "500 B", 2048: "2.0 KB", 3 << 20: "3.0 MB"}
	for n, want := range cases {
		if got := HumanSize(n); got != want {
			t.Errorf("HumanSize(%d) = %q, want %q", n, got, want)
		}
	}
}

func TestValidate(t *testing.T) {
	ok := domain.Artifact{ID: "a1", Name: "Logo", Kind: KindImage, Bytes: []byte{1}}
	if errs := Validate(ok); errs != nil {
		t.Errorf("valid image flagged: %v", errs)
	}
	ds := domain.Artifact{ID: "a2", Name: "Data", Kind: KindCSV, Columns: []string{"x"}}
	if errs := Validate(ds); errs != nil {
		t.Errorf("valid dataset flagged: %v", errs)
	}
	if errs := Validate(domain.Artifact{Kind: "bogus"}); len(errs) == 0 {
		t.Error("bogus artifact should be invalid")
	}
	if errs := Validate(domain.Artifact{ID: "a", Name: "n", Kind: KindImage}); len(errs) == 0 {
		t.Error("image with no bytes should be invalid")
	}
	if !IsBinaryKind(KindDocument) {
		t.Error("legacy account documents must remain blob-backed")
	}
	legacy := domain.Artifact{ID: "doc", Name: "statement.pdf", Kind: KindDocument, Bytes: []byte("%PDF-")}
	if errs := Validate(legacy); errs != nil {
		t.Errorf("legacy account document flagged: %v", errs)
	}
}

func TestCSVBytesRoundTrip(t *testing.T) {
	cols := []string{"date", "payee", "amount"}
	rows := [][]string{{"2026-01-02", "Corner, Cafe", "-4.50"}, {"2026-01-03", "Acme \"Payroll\"", "4000"}}
	out := CSVBytes(cols, rows)
	gotCols, gotRows, err := ParseCSV(out)
	if err != nil {
		t.Fatalf("re-parse: %v", err)
	}
	if len(gotCols) != 3 || gotCols[1] != "payee" {
		t.Fatalf("columns round-trip = %v", gotCols)
	}
	if len(gotRows) != 2 || gotRows[0][1] != "Corner, Cafe" || gotRows[1][1] != `Acme "Payroll"` {
		t.Fatalf("rows round-trip = %v", gotRows)
	}
}

// A cell that begins like a formula is text in the file, in the headings too. Numbers stay numbers, and the
// table that was given is not changed.
func TestCSVBytesHoldsNoFormula(t *testing.T) {
	columns, rows := []string{"=1+1", "Amount"}, [][]string{{"+1+1", "-4.50"}, {"-1+1", "+$1,300"}, {"@SUM(A1)", "12"}, {"\t=1", "\r=1"}}
	want := "'=1+1,Amount\n'+1+1,-4.50\n'-1+1,\"+$1,300\"\n'@SUM(A1),12\n'\t=1,\"'\r=1\"\n"
	if got := string(CSVBytes(columns, rows)); got != want {
		t.Errorf("got %q, want %q", got, want)
	}
	if columns[0] != "=1+1" || rows[0][0] != "+1+1" {
		t.Error("the table was changed")
	}
}
