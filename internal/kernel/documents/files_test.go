// SPDX-License-Identifier: MIT

package documents

import (
	"archive/zip"
	"bytes"
	"fmt"
	"reflect"
	"strings"
	"testing"

	"github.com/monstercameron/CashFlux/internal/kernel"
)

// pdfOf is a PDF with a text on each of its lines.
func pdfOf(lines ...string) []byte {
	var out bytes.Buffer
	out.WriteString("%PDF-1.4\n")
	for i, line := range lines {
		body := "BT\n(" + line + ") Tj\nET"
		fmt.Fprintf(&out, "%d 0 obj\n<<\n/Length %d\n>>\nstream\n%s\nendstream\nendobj\n", i+1, len(body), body)
	}
	out.WriteString("%%EOF\n")
	return out.Bytes()
}

// A real page shows all its lines in one stream, and says where each piece stands.
func TestTheLinesOfAPageKeepTheirAmounts(t *testing.T) { // #759
	h := newHome(t)
	page := "BT /F1 9 Tf 72 712 Td (Statement 06/01/2026 to 06/30/2026) Tj 0 -12 Td (06/15) Tj 50 0 Td (RENT MARKET ST) Tj 300 0 Td (-900.00) Tj -350 -12 Td (06/16) Tj 50 0 Td (COFFEE) Tj 300 0 Td (-5.50) Tj " +
		"-350 -12 Td (06/17) Tj 50 0 Td (HOTEL) Tj 300 0 Td (-1) Tj 7.7 0 Td (234.50) Tj ET"
	file := fmt.Sprintf("%%PDF-1.4\n1 0 obj\n<<\n/Length %d\n>>\nstream\n%s\nendstream\nendobj\n%%%%EOF\n", len(page), page)
	if _, err := h.s.Read(t.Context(), "page", File{Name: "page.pdf", Data: []byte(file), AccountID: "checking"}); err != nil {
		t.Fatal(err)
	}
	r := h.review("page")
	if r.Counts != (Counts{Lines: 3, New: 2, Need: 1}) || r.Lines.New[0].Amount.Amount != -900_00 || r.Lines.New[1].Amount.Amount != -5_50 {
		t.Fatalf("got %+v", r.Lines)
	}
	if r.Lines.New[0].Text != "RENT MARKET ST" || r.Lines.New[1].Text != "COFFEE" {
		t.Errorf("got %+v", r.Lines.New)
	}
	// It could be 234.50 as well, so a person looks at it.
	if l := r.Lines.Need[0]; l.Doubt != DoubtUnreadable {
		t.Errorf("got %+v", l)
	}
}

// workbookOf is an Excel file with one sheet. A cell that starts with "=" is a number.
func workbookOf(t *testing.T, rows ...[]string) []byte {
	t.Helper()
	var sheet strings.Builder
	sheet.WriteString(`<worksheet xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main"><sheetData>`)
	for i, row := range rows {
		fmt.Fprintf(&sheet, `<row r="%d">`, i+1)
		for j, cell := range row {
			at := fmt.Sprintf("%c%d", 'A'+j, i+1)
			if number, ok := strings.CutPrefix(cell, "="); ok {
				fmt.Fprintf(&sheet, `<c r="%s"><v>%s</v></c>`, at, number)
			} else {
				fmt.Fprintf(&sheet, `<c r="%s" t="inlineStr"><is><t>%s</t></is></c>`, at, cell)
			}
		}
		sheet.WriteString(`</row>`)
	}
	sheet.WriteString(`</sheetData></worksheet>`)
	var out bytes.Buffer
	w := zip.NewWriter(&out)
	for name, content := range map[string]string{
		"[Content_Types].xml":      `<Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types"/>`,
		"xl/worksheets/sheet1.xml": sheet.String(),
	} {
		part, err := w.Create(name)
		if err == nil {
			_, err = part.Write([]byte(content))
		}
		if err != nil {
			t.Fatal(err)
		}
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	return out.Bytes()
}

// The same three lines are booked whatever kind of file they come in (#480).
func TestAPDFAndAWorkbookBecomeTransactions(t *testing.T) {
	for name, data := range map[string][]byte{
		"june.pdf": pdfOf("Statement 06/01/2026 to 06/30/2026", "06/15 RENT -900.00", "06/16 COFFEE -5.50", "06/30 PAY 2,000.00"),
		"june.xlsx": workbookOf(t, []string{"Date", "Description", "Amount"}, []string{"06/15/2026", "RENT", "=-900"},
			[]string{"06/16/2026", "COFFEE", "=-5.5"}, []string{"06/30/2026", "PAY", "=2000"}),
	} {
		t.Run(name, func(t *testing.T) {
			h := newHome(t)
			out, err := h.s.Read(t.Context(), "june", File{Name: name, Data: data, AccountID: "checking"})
			if err != nil || out.NeedsService {
				t.Fatalf("got %+v, %v", out, err)
			}
			if r := h.review("june"); r.Counts != (Counts{Lines: 3, New: 3}) || r.Sums.Out.Amount != 905_50 || r.Sums.In.Amount != 2000_00 {
				t.Fatalf("got %+v, %+v", r.Counts, r.Sums)
			}
			h.add("june")
			h.want("checking 06-15 RENT -900.00", "checking 06-16 COFFEE -5.50", "checking 06-30 PAY 2000.00")
		})
	}
}

// Somebody who closes the app in the middle of a review finds it as they left it (#480).
func TestAReviewIsStillThereAfterTheAppWasClosed(t *testing.T) {
	h := newHome(t)
	h.read("june", "checking", june)
	h.ok(h.s.Categorize(t.Context(), "june", "food", "2"))
	h.decide("june", Decision{Kind: Leave}, "4")
	left := h.review("june")

	again, err := kernel.New(kernel.Config{Storage: h.Store, Clock: h.Clock, Identity: h.Identity, Reactions: Reactions(), Invariants: Invariants(), VerifyReads: true})
	if err != nil {
		t.Fatal(err)
	}
	h.Kernel, h.s = again, newService(again, nil)
	if found := h.review("june"); !reflect.DeepEqual(found, left) || found.Counts.New != 3 || found.Counts.Left != 1 {
		t.Fatalf("got\n%+v\nwant\n%+v", found, left)
	}
	if a := h.page(View{}).Answer; a.Case != Waiting || a.File != "june.csv" {
		t.Errorf("the page says %+v", a)
	}
	h.want()
	h.add("june")
	h.want("checking 06-15 RENT -900.00", "checking 06-16 SQ *COFFEE -5.50", "checking 06-30 PAY 2000.00")
}
