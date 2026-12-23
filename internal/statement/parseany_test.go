// SPDX-License-Identifier: MIT

package statement

import (
	"archive/zip"
	"bytes"
	"strings"
	"testing"
	"unicode/utf16"
)

func TestParseAny_OFX1(t *testing.T) {
	input := `OFXHEADER:100
DATA:OFXSGML
VERSION:102

<OFX>
<BANKMSGSRSV1>
<STMTTRNRS>
<STMTRS>
<BANKTRANLIST>
<STMTTRN>
<DTPOSTED>20260615
<TRNAMT>-45.00
<FITID>1
<NAME>Coffee Shop
</STMTTRN>
</BANKTRANLIST>
</STMTRS>
</STMTTRNRS>
</BANKMSGSRSV1>
</OFX>`

	rows, err := ParseAny(strings.NewReader(input), 2)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(rows) != 1 {
		t.Fatalf("expected 1 row, got %d", len(rows))
	}
	if rows[0].Amount != -4500 {
		t.Errorf("amount: got %d want -4500", rows[0].Amount)
	}
	if rows[0].Description != "Coffee Shop" {
		t.Errorf("description: got %q want %q", rows[0].Description, "Coffee Shop")
	}
	if rows[0].FITID != "1" {
		t.Errorf("FITID: got %q want %q", rows[0].FITID, "1")
	}
}

func TestParseAny_OFX2PreservesFITID(t *testing.T) {
	input := `<?xml version="1.0"?>
<OFX><BANKMSGSRSV1><STMTTRNRS><STMTRS><BANKTRANLIST>
<STMTTRN><DTPOSTED>20260615120000</DTPOSTED><TRNAMT>-45.00</TRNAMT><FITID>bank-transaction-42</FITID><NAME>Coffee Shop</NAME></STMTTRN>
</BANKTRANLIST></STMTRS></STMTTRNRS></BANKMSGSRSV1></OFX>`
	rows, err := ParseAny(strings.NewReader(input), 2)
	if err != nil {
		t.Fatalf("ParseAny() error: %v", err)
	}
	if len(rows) != 1 || rows[0].FITID != "bank-transaction-42" {
		t.Fatalf("rows = %+v, want one row with original FITID", rows)
	}
}

func TestParseAnyDecodesUTF16Statement(t *testing.T) {
	plain := "Date,Description,Amount\n2026-06-15,Coffee Shop,-45.00\n"
	units := utf16.Encode([]rune(plain))
	data := []byte{0xFE, 0xFF}
	for _, unit := range units {
		data = append(data, byte(unit>>8), byte(unit))
	}
	rows, err := ParseAny(bytes.NewReader(data), 2)
	if err != nil {
		t.Fatalf("ParseAny() error: %v", err)
	}
	if len(rows) != 1 || rows[0].Amount != -4500 {
		t.Fatalf("rows = %+v, want one -4500 row", rows)
	}
}

func TestParseAny_CSV(t *testing.T) {
	input := "Date,Description,Amount\n2026-06-15,Coffee Shop,-45.00\n2026-06-20,Payroll,1200.00"
	rows, err := ParseAny(strings.NewReader(input), 2)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	// The CSV parser (statement.Parse) handles this
	if len(rows) == 0 {
		t.Fatal("expected at least 1 row from CSV")
	}
}

func makeOrderedZip(t *testing.T, entries [][2]string) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for _, entry := range entries {
		w, err := zw.Create(entry[0])
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write([]byte(entry[1])); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

// Regression test for #876: ZIP writers that set data-descriptor bit 3 write
// compressed size 0 in local headers, so [Content_Types].xml before xl/ must
// still be recognized as XLSX via the central directory.
func TestParseAny_XLSXWithDataDescriptors(t *testing.T) {
	data := makeOrderedZip(t, [][2]string{
		{"[Content_Types].xml", `<?xml version="1.0" encoding="UTF-8"?><Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types"></Types>`},
		{"xl/sharedStrings.xml", `<?xml version="1.0" encoding="UTF-8"?><sst xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main"><si><t>Date</t></si><si><t>Description</t></si><si><t>Amount</t></si><si><t>Coffee Shop</t></si></sst>`},
		{"xl/worksheets/sheet1.xml", `<?xml version="1.0" encoding="UTF-8"?><worksheet xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main"><sheetData><row r="1"><c r="A1" t="s"><v>0</v></c><c r="B1" t="s"><v>1</v></c><c r="C1" t="s"><v>2</v></c></row><row r="2"><c r="A2" t="inlineStr"><is><t>2026-03-10</t></is></c><c r="B2" t="s"><v>3</v></c><c r="C2"><v>-999999.99</v></c></row></sheetData></worksheet>`},
	})
	rows, err := ParseAny(bytes.NewReader(data), 2)
	if err != nil {
		t.Fatalf("ParseAny(XLSX) error: %v", err)
	}
	if len(rows) != 1 || rows[0].Amount != -99999999 {
		t.Fatalf("rows = %+v, want one -99999999 row", rows)
	}
}

// Regression test for #876: DOCX archives with [Content_Types].xml first and
// ZIP data descriptors must be recognized via the central directory.
func TestParseAny_DOCXWithDataDescriptors(t *testing.T) {
	data := makeOrderedZip(t, [][2]string{
		{"[Content_Types].xml", `<?xml version="1.0" encoding="UTF-8"?><Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types"></Types>`},
		{"word/document.xml", `<?xml version="1.0" encoding="UTF-8"?><w:document xmlns:w="http://schemas.openxmlformats.org/wordprocessingml/2006/main"><w:body><w:tbl><w:tr><w:tc><w:p><w:r><w:t>Date</w:t></w:r></w:p></w:tc><w:tc><w:p><w:r><w:t>Description</w:t></w:r></w:p></w:tc><w:tc><w:p><w:r><w:t>Amount</w:t></w:r></w:p></w:tc></w:tr><w:tr><w:tc><w:p><w:r><w:t>2026-03-11</w:t></w:r></w:p></w:tc><w:tc><w:p><w:r><w:t>Bakery</w:t></w:r></w:p></w:tc><w:tc><w:p><w:r><w:t>-19.99</w:t></w:r></w:p></w:tc></w:tr></w:tbl></w:body></w:document>`},
	})
	rows, err := ParseAny(bytes.NewReader(data), 2)
	if err != nil {
		t.Fatalf("ParseAny(DOCX) error: %v", err)
	}
	if len(rows) != 1 || rows[0].Amount != -1999 {
		t.Fatalf("rows = %+v, want one -1999 row", rows)
	}
}
