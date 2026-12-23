// SPDX-License-Identifier: MIT

package statement

import (
	"archive/zip"
	"bytes"
	"encoding/binary"
	"fmt"
	"io"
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

// assertLocalHeaderHasDataDescriptor verifies that the first ZIP entry in data
// uses general-purpose bit 3 (data descriptor) with zeroed local-header sizes,
// as produced by streaming writers (Go archive/zip, Excel/Sheets/LibreOffice).
func assertLocalHeaderHasDataDescriptor(t *testing.T, data []byte) {
	t.Helper()
	if len(data) < 30 || !bytes.Equal(data[:4], []byte("PK\x03\x04")) {
		t.Fatalf("missing local file header signature")
	}
	flags := binary.LittleEndian.Uint16(data[6:8])
	compSize := binary.LittleEndian.Uint32(data[18:22])
	uncompSize := binary.LittleEndian.Uint32(data[22:26])
	if flags&0x0008 == 0 || compSize != 0 || uncompSize != 0 {
		t.Fatalf("expected bit-3 data descriptor with zero local sizes, got flags=0x%04x comp=%d uncomp=%d", flags, compSize, uncompSize)
	}
}

// Regression test for #876: a realistic .xlsx archive laid out the way Excel
// and spreadsheet libraries write OOXML ([Content_Types].xml, _rels/.rels,
// xl/workbook.xml, xl/_rels/workbook.xml.rels, xl/styles.xml,
// xl/sharedStrings.xml, xl/worksheets/sheet1.xml) with ZIP data descriptors.
func TestParseAny_RealisticXLSXWithDataDescriptors(t *testing.T) {
	data := makeOrderedZip(t, [][2]string{
		{"[Content_Types].xml", `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types">
  <Default Extension="rels" ContentType="application/vnd.openxmlformats-package.relationships+xml"/>
  <Default Extension="xml" ContentType="application/xml"/>
  <Override PartName="/xl/workbook.xml" ContentType="application/vnd.openxmlformats-officedocument.spreadsheetml.sheet.main+xml"/>
  <Override PartName="/xl/worksheets/sheet1.xml" ContentType="application/vnd.openxmlformats-officedocument.spreadsheetml.worksheet+xml"/>
  <Override PartName="/xl/styles.xml" ContentType="application/vnd.openxmlformats-officedocument.spreadsheetml.styles+xml"/>
  <Override PartName="/xl/sharedStrings.xml" ContentType="application/vnd.openxmlformats-officedocument.spreadsheetml.sharedStrings+xml"/>
</Types>`},
		{"_rels/.rels", `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships">
  <Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/officeDocument" Target="xl/workbook.xml"/>
</Relationships>`},
		{"xl/workbook.xml", `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<workbook xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main" xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships">
  <sheets><sheet name="Statement" sheetId="1" r:id="rId1"/></sheets>
</workbook>`},
		{"xl/_rels/workbook.xml.rels", `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships">
  <Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/worksheet" Target="worksheets/sheet1.xml"/>
  <Relationship Id="rId2" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/styles" Target="styles.xml"/>
  <Relationship Id="rId3" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/sharedStrings" Target="sharedStrings.xml"/>
</Relationships>`},
		{"xl/styles.xml", `<?xml version="1.0" encoding="UTF-8" standalone="yes"?><styleSheet xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main"/>`},
		{"xl/sharedStrings.xml", `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<sst xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main" count="7" uniqueCount="7">
  <si><t>Date</t></si>
  <si><t>Description</t></si>
  <si><t>Amount</t></si>
  <si><t>Corner Grocery</t></si>
  <si><t>Payroll Deposit</t></si>
  <si><t>City Transit</t></si>
  <si><t>Bookstore</t></si>
</sst>`},
		{"xl/worksheets/sheet1.xml", `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<worksheet xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main">
  <sheetData>
    <row r="1"><c r="A1" t="s"><v>0</v></c><c r="B1" t="s"><v>1</v></c><c r="C1" t="s"><v>2</v></c></row>
    <row r="2"><c r="A2" t="inlineStr"><is><t>2026-03-04</t></is></c><c r="B2" t="s"><v>3</v></c><c r="C2"><v>-42.37</v></c></row>
    <row r="3"><c r="A3" t="inlineStr"><is><t>2026-03-05</t></is></c><c r="B3" t="s"><v>4</v></c><c r="C3"><v>2450.00</v></c></row>
    <row r="4"><c r="A4" t="inlineStr"><is><t>2026-03-06</t></is></c><c r="B4" t="s"><v>5</v></c><c r="C4"><v>-2.75</v></c></row>
  </sheetData>
</worksheet>`},
	})
	assertLocalHeaderHasDataDescriptor(t, data)

	// Call the exact import function the Documents page calls for structured sources.
	rows, err := ParseAny(strings.NewReader(string(data)), 2)
	if err != nil {
		t.Fatalf("ParseAny(XLSX) error: %v", err)
	}
	wantAmounts := []int64{-4237, 245000, -275}
	wantDescs := []string{"Corner Grocery", "Payroll Deposit", "City Transit"}
	if len(rows) != len(wantAmounts) {
		t.Fatalf("ParseAny(XLSX) got %d rows (%+v), want %d", len(rows), rows, len(wantAmounts))
	}
	for i := range wantAmounts {
		if rows[i].Amount != wantAmounts[i] || rows[i].Description != wantDescs[i] {
			t.Errorf("row[%d] = {%q, %d}, want {%q, %d}", i, rows[i].Description, rows[i].Amount, wantDescs[i], wantAmounts[i])
		}
	}
}

// Regression test for #876: a realistic .docx archive laid out the way Word
// and document libraries write OOXML ([Content_Types].xml, _rels/.rels,
// word/_rels/document.xml.rels, word/styles.xml, word/document.xml) with ZIP
// data descriptors.
func TestParseAny_RealisticDOCXWithDataDescriptors(t *testing.T) {
	data := makeOrderedZip(t, [][2]string{
		{"[Content_Types].xml", `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types">
  <Default Extension="rels" ContentType="application/vnd.openxmlformats-package.relationships+xml"/>
  <Default Extension="xml" ContentType="application/xml"/>
  <Override PartName="/word/document.xml" ContentType="application/vnd.openxmlformats-officedocument.wordprocessingml.document.main+xml"/>
  <Override PartName="/word/styles.xml" ContentType="application/vnd.openxmlformats-officedocument.wordprocessingml.styles+xml"/>
</Types>`},
		{"_rels/.rels", `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships">
  <Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/officeDocument" Target="word/document.xml"/>
</Relationships>`},
		{"word/_rels/document.xml.rels", `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships">
  <Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/styles" Target="styles.xml"/>
</Relationships>`},
		{"word/styles.xml", `<?xml version="1.0" encoding="UTF-8" standalone="yes"?><w:styles xmlns:w="http://schemas.openxmlformats.org/wordprocessingml/2006/main"/>`},
		{"word/document.xml", `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<w:document xmlns:w="http://schemas.openxmlformats.org/wordprocessingml/2006/main">
  <w:body>
    <w:p><w:r><w:t>Monthly Card Statement</w:t></w:r></w:p>
    <w:tbl>
      <w:tr>
        <w:tc><w:p><w:r><w:t>Date</w:t></w:r></w:p></w:tc>
        <w:tc><w:p><w:r><w:t>Description</w:t></w:r></w:p></w:tc>
        <w:tc><w:p><w:r><w:t>Amount</w:t></w:r></w:p></w:tc>
      </w:tr>
      <w:tr>
        <w:tc><w:p><w:r><w:t>2026-03-10</w:t></w:r></w:p></w:tc>
        <w:tc><w:p><w:r><w:t>Neighborhood Bakery</w:t></w:r></w:p></w:tc>
        <w:tc><w:p><w:r><w:t>-19.99</w:t></w:r></w:p></w:tc>
      </w:tr>
      <w:tr>
        <w:tc><w:p><w:r><w:t>2026-03-11</w:t></w:r></w:p></w:tc>
        <w:tc><w:p><w:r><w:t>Hardware Store Refund</w:t></w:r></w:p></w:tc>
        <w:tc><w:p><w:r><w:t>14.50</w:t></w:r></w:p></w:tc>
      </w:tr>
    </w:tbl>
  </w:body>
</w:document>`},
	})
	assertLocalHeaderHasDataDescriptor(t, data)

	rows, err := ParseAny(strings.NewReader(string(data)), 2)
	if err != nil {
		t.Fatalf("ParseAny(DOCX) error: %v", err)
	}
	wantAmounts := []int64{-1999, 1450}
	wantDescs := []string{"Neighborhood Bakery", "Hardware Store Refund"}
	if len(rows) != len(wantAmounts) {
		t.Fatalf("ParseAny(DOCX) got %d rows (%+v), want %d", len(rows), rows, len(wantAmounts))
	}
	for i := range wantAmounts {
		if rows[i].Amount != wantAmounts[i] || rows[i].Description != wantDescs[i] {
			t.Errorf("row[%d] = {%q, %d}, want {%q, %d}", i, rows[i].Description, rows[i].Amount, wantDescs[i], wantAmounts[i])
		}
	}
}

// Verify all archive safety limits (file size, entry count, and decompressed size)
// still hold for files with data descriptors, including when local-header sizes are
// zero or spoofed to a wrong small value.
func TestParseAny_ZipLimitsEnforcedWithDataDescriptors(t *testing.T) {
	t.Run("file_size_limit", func(t *testing.T) {
		// Stream slightly more than the 50 MiB ParseAny limit without pre-allocating it.
		oversized := io.MultiReader(
			bytes.NewReader([]byte("PK\x03\x04")),
			io.LimitReader(zeroReader{}, 50<<20),
		)
		if _, err := ParseAny(oversized, 2); err == nil || !strings.Contains(err.Error(), "exceeds") {
			t.Fatalf("oversized input err = %v, want file-size limit error", err)
		}
	})

	t.Run("entry_count_limit_with_data_descriptors", func(t *testing.T) {
		const limit = 1_000
		entries := make([][2]string, 0, limit+2)
		entries = append(entries, [2]string{"[Content_Types].xml", "<Types/>"})
		entries = append(entries, [2]string{"xl/worksheets/sheet1.xml", "<worksheet><sheetData/></worksheet>"})
		for i := range limit {
			entries = append(entries, [2]string{fmt.Sprintf("xl/extra/%04d.xml", i), "x"})
		}
		data := makeOrderedZip(t, entries)
		assertLocalHeaderHasDataDescriptor(t, data)
		if _, err := ParseAny(bytes.NewReader(data), 2); err == nil || !strings.Contains(err.Error(), "entry count") {
			t.Fatalf("too many entries err = %v, want entry-count limit error", err)
		}
	})

	t.Run("unpacked_size_limit_with_zero_local_header_sizes", func(t *testing.T) {
		// 50 MiB + 4 KiB of XML whitespace compresses to ~50 KiB in deflate while
		// using bit-3 data descriptors (local header compSize == 0, uncompSize == 0).
		bomb := makeZipWithRepeatedEntry(t, "[Content_Types].xml", "<Types/>", "xl/worksheets/sheet1.xml", (50<<20)+4096)
		assertLocalHeaderHasDataDescriptor(t, bomb)
		if _, err := ParseAny(bytes.NewReader(bomb), 2); err == nil || !strings.Contains(err.Error(), "decompressed size exceeds") {
			t.Fatalf("XLSX zip bomb err = %v, want decompressed size limit error", err)
		}
	})

	t.Run("unpacked_size_limit_with_wrong_local_header_sizes", func(t *testing.T) {
		// Same compressed bomb for DOCX, with local header sizes explicitly tampered
		// to small wrong non-zero values (12 bytes) to verify limits ignore local headers.
		bomb := makeZipWithRepeatedEntry(t, "[Content_Types].xml", "<Types/>", "word/document.xml", (50<<20)+4096)
		tampered := append([]byte(nil), bomb...)
		for offset := 0; offset >= 0; {
			idx := bytes.Index(tampered[offset:], []byte("PK\x03\x04"))
			if idx < 0 {
				break
			}
			at := offset + idx
			if at+26 <= len(tampered) {
				binary.LittleEndian.PutUint32(tampered[at+18:at+22], 12)
				binary.LittleEndian.PutUint32(tampered[at+22:at+26], 12)
			}
			offset = at + 4
		}
		if _, err := ParseAny(bytes.NewReader(tampered), 2); err == nil || !strings.Contains(err.Error(), "decompressed size exceeds") {
			t.Fatalf("tampered DOCX zip bomb err = %v, want decompressed size limit error", err)
		}
	})
}

type zeroReader struct{}

func (zeroReader) Read(p []byte) (int, error) {
	clear(p)
	return len(p), nil
}

func makeZipWithRepeatedEntry(t *testing.T, firstName, firstBody, bombName string, bombSize int) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	w1, err := zw.Create(firstName)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w1.Write([]byte(firstBody)); err != nil {
		t.Fatal(err)
	}
	w2, err := zw.Create(bombName)
	if err != nil {
		t.Fatal(err)
	}
	chunk := bytes.Repeat([]byte(" "), 64*1024)
	for remaining := bombSize; remaining > 0; {
		n := min(remaining, len(chunk))
		if _, err := w2.Write(chunk[:n]); err != nil {
			t.Fatal(err)
		}
		remaining -= n
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}
