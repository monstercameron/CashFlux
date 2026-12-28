// SPDX-License-Identifier: MIT

package xlsx_test

import (
	"archive/zip"
	"bytes"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/monstercameron/CashFlux/internal/xlsx"
)

// buildXLSX constructs a minimal .xlsx byte slice in memory.
// shared is the list of shared strings; cells is a slice of (col, row, type, value) tuples
// where type "s" means shared-string index in value, "n" means numeric, "i" means inlineStr.
func buildXLSX(shared []string, rows [][]testCell) []byte {
	var buf bytes.Buffer
	w := zip.NewWriter(&buf)

	// [Content_Types].xml — required by the zip spec but not parsed by our reader.
	addEntry(w, "[Content_Types].xml", `<?xml version="1.0"?>
<Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types">
  <Default Extension="rels" ContentType="application/vnd.openxmlformats-package.relationships+xml"/>
  <Override PartName="/xl/workbook.xml" ContentType="application/vnd.openxmlformats-officedocument.spreadsheetml.sheet.main+xml"/>
</Types>`)

	// xl/sharedStrings.xml
	if len(shared) > 0 {
		var sb strings.Builder
		sb.WriteString(`<?xml version="1.0" encoding="UTF-8"?>`)
		sb.WriteString(`<sst xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main">`)
		for _, s := range shared {
			sb.WriteString(fmt.Sprintf("<si><t>%s</t></si>", xmlEscape(s)))
		}
		sb.WriteString(`</sst>`)
		addEntry(w, "xl/sharedStrings.xml", sb.String())
	}

	// xl/worksheets/sheet1.xml
	var sb strings.Builder
	sb.WriteString(`<?xml version="1.0" encoding="UTF-8"?>`)
	sb.WriteString(`<worksheet xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main"><sheetData>`)
	for ri, row := range rows {
		sb.WriteString(fmt.Sprintf(`<row r="%d">`, ri+1))
		for _, c := range row {
			ref := fmt.Sprintf("%s%d", colLetter(c.col), ri+1)
			switch c.typ {
			case "s":
				sb.WriteString(fmt.Sprintf(`<c r="%s" t="s"><v>%s</v></c>`, ref, c.val))
			case "i":
				sb.WriteString(fmt.Sprintf(`<c r="%s" t="inlineStr"><is><t>%s</t></is></c>`, ref, xmlEscape(c.val)))
			default: // numeric
				sb.WriteString(fmt.Sprintf(`<c r="%s"><v>%s</v></c>`, ref, c.val))
			}
		}
		sb.WriteString(`</row>`)
	}
	sb.WriteString(`</sheetData></worksheet>`)
	addEntry(w, "xl/worksheets/sheet1.xml", sb.String())

	w.Close()
	return buf.Bytes()
}

type testCell struct {
	col int    // 0-based
	typ string // "s", "i", or "" (numeric)
	val string
}

func addEntry(w *zip.Writer, name, content string) {
	f, _ := w.Create(name)
	f.Write([]byte(content))
}

func colLetter(col int) string {
	// Single-letter only (A–Z) sufficient for tests.
	return string(rune('A' + col))
}

func xmlEscape(s string) string {
	s = strings.ReplaceAll(s, "&", "&amp;")
	s = strings.ReplaceAll(s, "<", "&lt;")
	s = strings.ReplaceAll(s, ">", "&gt;")
	s = strings.ReplaceAll(s, `"`, "&quot;")
	return s
}

func TestParse_SharedStrings(t *testing.T) {
	shared := []string{"Date", "Description", "Amount", "2024-01-15", "Grocery store", "Coffee shop"}
	rows := [][]testCell{
		{{0, "s", "0"}, {1, "s", "1"}, {2, "s", "2"}},
		{{0, "s", "3"}, {1, "s", "4"}, {2, "", "4599"}},
		{{0, "s", "3"}, {1, "s", "5"}, {2, "", "350"}},
	}
	data := buildXLSX(shared, rows)

	got, err := xlsx.Parse(data)
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	if len(got) != 3 {
		t.Fatalf("want 3 rows, got %d", len(got))
	}

	cases := []struct {
		row, col int
		want     string
	}{
		{0, 0, "Date"},
		{0, 1, "Description"},
		{0, 2, "Amount"},
		{1, 1, "Grocery store"},
		{1, 2, "4599"},
		{2, 1, "Coffee shop"},
	}
	for _, tc := range cases {
		if got[tc.row][tc.col] != tc.want {
			t.Errorf("row %d col %d: want %q, got %q", tc.row, tc.col, tc.want, got[tc.row][tc.col])
		}
	}
}

func TestParse_InlineStrings(t *testing.T) {
	rows := [][]testCell{
		{{0, "i", "Name"}, {1, "i", "Score"}},
		{{0, "i", "Alice"}, {1, "", "95"}},
	}
	data := buildXLSX(nil, rows)

	got, err := xlsx.Parse(data)
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	if len(got) != 2 {
		t.Fatalf("want 2 rows, got %d", len(got))
	}
	if got[0][0] != "Name" {
		t.Errorf("want Name, got %q", got[0][0])
	}
	if got[1][1] != "95" {
		t.Errorf("want 95, got %q", got[1][1])
	}
}

func TestParse_NumericOnly(t *testing.T) {
	rows := [][]testCell{
		{{0, "", "100"}, {1, "", "200"}, {2, "", "300"}},
	}
	data := buildXLSX(nil, rows)

	got, err := xlsx.Parse(data)
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	if len(got) != 1 || len(got[0]) != 3 {
		t.Fatalf("unexpected shape: %v", got)
	}
	if got[0][2] != "300" {
		t.Errorf("want 300, got %q", got[0][2])
	}
}

func TestParse_EmptyArchive(t *testing.T) {
	// Zip archive that has no sheet1.xml — should return an error.
	var buf bytes.Buffer
	w := zip.NewWriter(&buf)
	addEntry(w, "xl/workbook.xml", "<workbook/>")
	w.Close()

	_, err := xlsx.Parse(buf.Bytes())
	if err == nil {
		t.Fatal("expected error for missing sheet1.xml")
	}
}

func TestParse_NotAZip(t *testing.T) {
	_, err := xlsx.Parse([]byte("not a zip"))
	if err == nil {
		t.Fatal("expected error for non-zip data")
	}
}

func TestParse_ZipBombEntryCount(t *testing.T) {
	var buf bytes.Buffer
	w := zip.NewWriter(&buf)
	// Write 1001 entries (one over the cap of 1000).
	for i := 0; i < 1001; i++ {
		addEntry(w, fmt.Sprintf("junk/%d.xml", i), "<x/>")
	}
	w.Close()

	_, err := xlsx.Parse(buf.Bytes())
	if err == nil {
		t.Fatal("expected zip-bomb entry-count error")
	}
	if !strings.Contains(err.Error(), "exceeds limit") {
		t.Errorf("unexpected error: %v", err)
	}
}

// Excel stores the binary number closest to what was typed, with up to 17 digits.
func TestNumbersAreWhatWasTyped(t *testing.T) {
	for stored, want := range map[string]string{
		"42.369999999999997": "42.37", "-42.369999999999997": "-42.37", "4.3499999999999996": "4.35",
		"0.30000000000000004": "0.3", "1234.5": "1234.5", "1850": "1850", "45306": "45306", "0": "0", "-0": "0",
		"1.2345E7": "12345000", "5.0000000000000003E-2": "0.05", "123456789012.35001": "123456789012.35",
		"": "", "#N/A": "#N/A", "1e999999999": "1e999999999",
	} {
		got, err := xlsx.Parse(buildXLSX(nil, [][]testCell{{{0, "", stored}}}))
		if err != nil || len(got) != 1 || got[0][0] != want {
			t.Errorf("%s was read as %v, %v, want %s", stored, got, err, want)
		}
	}
}

// sheet is a file with these rows as they stand in the worksheet.
func sheet(rows string) []byte {
	var buf bytes.Buffer
	w := zip.NewWriter(&buf)
	addEntry(w, "xl/worksheets/sheet1.xml", `<worksheet><sheetData>`+rows+`</sheetData></worksheet>`)
	w.Close()
	return buf.Bytes()
}

// A cell can say that it stands in any column, and every row is filled up to its last cell.
func TestAFileThatSaysItIsHugeIsRefused(t *testing.T) {
	for name, rows := range map[string]string{
		"after the last column": `<row><c r="XFE1"><v>1</v></c></row>`,
		"far after it":          `<row><c r="ZZZZZZZZ1"><v>1</v></c></row>`,
		"further than a number": `<row><c r="` + strings.Repeat("Z", 40) + `1"><v>1</v></c></row>`,
		"many wide rows":        strings.Repeat(`<row><c r="XFD1"><v>1</v></c></row>`, 400),
	} {
		if got, err := xlsx.Parse(sheet(rows)); err == nil {
			t.Errorf("%s: read %d rows", name, len(got))
		}
	}
	got, err := xlsx.Parse(sheet(`<row><c r="XFD1"><v>1</v></c></row>`))
	if err != nil || len(got) != 1 || len(got[0]) != 16384 || got[0][16383] != "1" {
		t.Errorf("the last column: %v", err)
	}
}

// The place of a cell may be left out. Then it is the one after the cell before.
func TestCellsThatDoNotSayWhereTheyAre(t *testing.T) {
	got, err := xlsx.Parse(sheet(`<row><c><v>1</v></c><c><v>2</v></c><c r="D2"><v>4</v></c><c><v>5</v></c></row>` +
		`<row r="3"><c r="B3"><v>2</v></c><c r="3"><v>3</v></c></row>`))
	want := [][]string{{"1", "2", "", "4", "5"}, {"", "2", "3"}}
	if err != nil || len(got) != 2 || !slices.Equal(got[0], want[0]) || !slices.Equal(got[1], want[1]) {
		t.Errorf("got %q, %v", got, err)
	}
	if _, err := xlsx.Parse(sheet(`<row><c r="XFD1"><v>1</v></c><c><v>2</v></c></row>`)); err == nil {
		t.Error("a cell after the last column was read")
	}
}

// Whatever is in the worksheet or the file, it is read or refused.
func FuzzParse(f *testing.F) {
	f.Add([]byte(`<row r="1"><c r="B1" t="s"><v>0</v></c><c r="A1" t="inlineStr"><is><t>x</t></is></c></row>`))
	f.Add([]byte(`<row><c r="1"><v>1e9</v></c><c><v></v></c><c r="$%5" t="s"><v>-1</v></c></row><row/>`))
	f.Add([]byte(`<row><c r="AAAAAAAAAAAAAAAAAAAAAAA1" t="b"><v>2</v></c>`))
	f.Fuzz(func(t *testing.T, data []byte) {
		xlsx.Parse(data)
		rows, err := xlsx.Parse(sheet(string(data)))
		for _, row := range rows {
			if err != nil || len(row) > 16384 {
				t.Fatalf("%d cells in a row, %v", len(row), err)
			}
		}
	})
}

// filesOf is a zip archive with these files.
func filesOf(t *testing.T, files map[string]string) []byte {
	t.Helper()
	var out bytes.Buffer
	w := zip.NewWriter(&out)
	for name, content := range files {
		addEntry(w, name, content)
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	return out.Bytes()
}

func one(text string) string {
	return `<worksheet><sheetData><row r="1"><c r="A1" t="inlineStr"><is><t>` + text + `</t></is></c></row></sheetData></worksheet>`
}

func TestAWorkbookHasAllItsSheets(t *testing.T) {
	const related = `xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships"`
	files := map[string]string{
		"xl/workbook.xml": `<workbook ` + related + `><workbookPr date1904="1"/><sheets><sheet name="September" sheetId="2" r:id="b"/>` +
			`<sheet name="Chart" sheetId="4" r:id="c"/><sheet name="August" sheetId="1" state="hidden" r:id="a"/></sheets></workbook>`,
		"xl/_rels/workbook.xml.rels": `<Relationships><Relationship Id="a" Target="worksheets/sheet1.xml"/><Relationship Id="b" Target="/xl/worksheets/data.xml"/>` +
			`<Relationship Id="c" Target="chartsheets/sheet1.xml"/></Relationships>`,
		"xl/worksheets/sheet1.xml": one("aug"), "xl/worksheets/data.xml": one("sep"), "xl/worksheets/sheet10.xml": one("ten"), "xl/worksheets/sheet9.xml": one("nine"),
		"xl/chartsheets/sheet1.xml": "<chartsheet/>",
	}
	book, err := xlsx.Open(filesOf(t, files))
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, s := range book.Sheets {
		got = append(got, fmt.Sprint(s.Name, " ", s.Rows[0][0], " ", s.Hidden))
	}
	if want := []string{"September sep false", "August aug true", "sheet9 nine false", "sheet10 ten false"}; !slices.Equal(got, want) || !book.From1904 {
		t.Errorf("got %q, 1904: %v, want %q", got, book.From1904, want)
	}
	// Without the list of files the tabs are numbered as their files are.
	delete(files, "xl/_rels/workbook.xml.rels")
	files["xl/workbook.xml"] = `<workbook><sheets><sheet name="First"/></sheets></workbook>`
	if book, err = xlsx.Open(filesOf(t, files)); err != nil || book.Sheets[0].Name != "First" || book.Sheets[0].Rows[0][0] != "aug" || len(book.Sheets) != 4 || book.From1904 {
		t.Errorf("got %+v, %v", book, err)
	}
	for _, name := range []string{"xl/workbook.xml", "xl/worksheets/sheet9.xml", "xl/sharedStrings.xml"} {
		was := files[name]
		files[name] = "<broken"
		if _, err := xlsx.Open(filesOf(t, files)); err == nil {
			t.Errorf("a damaged %s was passed over", name)
		}
		if files[name] = was; was == "" {
			delete(files, name)
		}
	}
}
