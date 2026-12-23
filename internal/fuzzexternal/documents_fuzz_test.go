// SPDX-License-Identifier: MIT

package fuzzexternal

import (
	"bytes"
	"fmt"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/artifacts"
	"github.com/monstercameron/CashFlux/internal/csvsafe"
	"github.com/monstercameron/CashFlux/internal/docx"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/ofx"
	"github.com/monstercameron/CashFlux/internal/pdftext"
	"github.com/monstercameron/CashFlux/internal/statement"
	"github.com/monstercameron/CashFlux/internal/store"
	"github.com/monstercameron/CashFlux/internal/txncsv"
	"github.com/monstercameron/CashFlux/internal/xlsx"
)

var csvCorpus = [][]byte{
	[]byte("Date,Description,Amount\n2026-03-10,Coffee Shop,-4.75\n2026-03-11,Paycheck,2500.00\n"),
	[]byte("Date;Payee;Debit;Credit\n10/03/2026;Bakery;12,50;\n11/03/2026;Refund;;5,00\n"),
	[]byte("\xef\xbb\xbfid,date,account_id,payee,desc,category_id,amount,currency,transfer_account_id,cleared,tags,member_id,source,transfer_group_id,cashflux_export\nt1,2026-03-10,a1,=SUM(A1),desc,c1,-10.00,USD,,true,[],m1,manual,,cashflux-csv-v2\n"),
	[]byte(`"Date","Memo","Amount"` + "\n" + `"2026-03-10","Line 1` + "\n" + `Line 2","($1,234.56)"`),
	[]byte(""),
	[]byte(",,,,,\n\"unterminated"),
}

var ofxCorpus = [][]byte{
	// OFX 1.x SGML bank statement.
	[]byte("OFXHEADER:100\nDATA:OFXSGML\nVERSION:102\n\n<OFX><BANKMSGSRSV1><STMTTRNRS><STMTRS><CURDEF>USD<BANKACCTFROM><ACCTID>1234</BANKACCTFROM><BANKTRANLIST><STMTTRN><TRNTYPE>DEBIT<DTPOSTED>20260310120000<TRNAMT>-42.50<FITID>1<NAME>GROCERY</STMTTRN></BANKTRANLIST><LEDGERBAL><BALAMT>957.50<DTASOF>20260311</LEDGERBAL></STMTRS></STMTTRNRS></BANKMSGSRSV1></OFX>"),
	// OFX 2.x XML.
	[]byte(`<?xml version="1.0" encoding="UTF-8"?><?OFX OFXHEADER="200" VERSION="220"?><OFX><BANKMSGSRSV1><STMTTRNRS><STMTRS><CURDEF>EUR</CURDEF><BANKTRANLIST><STMTTRN><DTPOSTED>20260314</DTPOSTED><TRNAMT>-7.25</TRNAMT><FITID>x2</FITID><NAME>Cafe &amp; Co</NAME></STMTTRN></BANKTRANLIST></STMTRS></STMTTRNRS></BANKMSGSRSV1></OFX>`),
	// Truncated OFX.
	[]byte("OFXHEADER:100\n<OFX><BANKMSGSRSV1><STMTTRNRS><STMTRS><BANKTRANLIST><STMTTRN><TRNAMT>-12"),
}

var qfxCorpus = [][]byte{
	// QFX (Intuit Quicken OFX variant with INTU.BID and credit-card statement).
	[]byte("OFXHEADER:100\nDATA:OFXSGML\nVERSION:102\nSECURITY:NONE\nENCODING:USASCII\nCHARSET:1252\nCOMPRESSION:NONE\nOLDFILEUID:NONE\nNEWFILEUID:NONE\n\n<OFX><SIGNONMSGSRSV1><SONRS><INTU.BID>3000<INTU.USERID>u1</SONRS></SIGNONMSGSRSV1><CREDITCARDMSGSRSV1><CCSTMTTRNRS><CCSTMTRS><CURDEF>USD<CCACCTFROM><ACCTID>9999</ACCTID></CCACCTFROM><BANKTRANLIST><STMTTRN><TRNTYPE>DEBIT</TRNTYPE><DTPOSTED>20260312</DTPOSTED><TRNAMT>-19.95</TRNAMT><FITID>qfx-1</FITID><NAME>STREAMING</NAME><MEMO>Monthly</MEMO></STMTTRN></BANKTRANLIST><LEDGERBAL><BALAMT>-19.95</BALAMT><DTASOF>20260312</DTASOF></LEDGERBAL></CCSTMTRS></CCSTMTTRNRS></CREDITCARDMSGSRSV1></OFX>"),
	// Truncated QFX.
	[]byte("OFXHEADER:100\n<OFX><SIGNONMSGSRSV1><SONRS><INTU.BID>3000</SONRS></SIGNONMSGSRSV1><CREDITCARDMSGSRSV1><CCSTMTTRNRS><CCSTMTRS><BANKTRANLIST><STMTTRN><TRNAMT>-5"),
}

func checkCSVInput(t *testing.T, data []byte) {
	t.Helper()
	if len(data) > maxFuzzInput {
		return
	}
	started := time.Now()
	_, errParse := statement.Parse(string(data), 2)
	checkReadableError(t, "statement.Parse(CSV)", errParse)
	_, errAny := statement.ParseAny(bytes.NewReader(data), 2)
	checkReadableError(t, "statement.ParseAny(CSV)", errAny)
	_, errOpen := statement.Open(data)
	checkReadableError(t, "statement.Open(CSV)", errOpen)

	txns, errCSV := store.TransactionsFromCSV(data, "USD", nil)
	checkReadableError(t, "store.TransactionsFromCSV", errCSV)
	if errCSV == nil && len(txns) > 0 && len(txns) <= 200 {
		// Round-trip: what is read and written again keeps the exact same count and amounts (size & sign).
		written, err := txncsv.Write(txns, txncsv.Names{}, nil)
		if err != nil {
			t.Fatalf("txncsv.Write failed after successful import: %v", err)
		}
		back, err := store.TransactionsFromCSV(written, "USD", nil)
		if err != nil {
			t.Fatalf("TransactionsFromCSV failed on its own re-export: %v", err)
		}
		if len(back) != len(txns) {
			t.Fatalf("CSV round-trip count = %d, want %d", len(back), len(txns))
		}
		for i := range txns {
			if back[i].Amount != txns[i].Amount {
				t.Fatalf("CSV round-trip row %d amount = %+v, want %+v", i, back[i].Amount, txns[i].Amount)
			}
		}
	}

	_, _, errRes := store.TransactionsFromCSVResilient(data, "USD", nil)
	checkReadableError(t, "store.TransactionsFromCSVResilient", errRes)
	_, _, errArt := artifacts.ParseCSV(data)
	checkReadableError(t, "artifacts.ParseCSV", errArt)

	text := string(data)
	if len(text) <= 4096 {
		guarded := csvsafe.Guard(text)
		if restored := csvsafe.Restore(guarded); restored != text {
			t.Fatalf("csvsafe round-trip mismatch for %q: got %q", text, restored)
		}
	}
	checkElapsed(t, "CSV", started, parseTimeLimit)
}

func checkOFXQFXInput(t *testing.T, label string, data []byte) {
	t.Helper()
	if len(data) > maxFuzzInput {
		return
	}
	started := time.Now()
	text := string(data)
	_ = ofx.IsOFX(text)
	_, errRead := ofx.Read(text)
	checkReadableError(t, label+" ofx.Read", errRead)

	rows1, err1 := ofx.Parse(bytes.NewReader(data), 2)
	checkReadableError(t, label+" ofx.Parse", err1)
	rows2, err2 := ofx.Parse(bytes.NewReader(data), 2)
	if (err1 == nil) != (err2 == nil) || (err1 == nil && !reflect.DeepEqual(rows1, rows2)) {
		t.Fatalf("%s ofx.Parse non-deterministic: (%d,%v) vs (%d,%v)", label, len(rows1), err1, len(rows2), err2)
	}

	_, errOpen := statement.Open(data)
	checkReadableError(t, label+" statement.Open", errOpen)
	_, errAny := statement.ParseAny(bytes.NewReader(data), 2)
	checkReadableError(t, label+" statement.ParseAny", errAny)
	checkElapsed(t, label, started, parseTimeLimit)
}

func checkXLSXInput(t *testing.T, data []byte) {
	t.Helper()
	if len(data) > maxFuzzInput {
		return
	}
	started := time.Now()
	grid1, err1 := xlsx.Parse(data)
	checkReadableError(t, "xlsx.Parse", err1)
	grid2, err2 := xlsx.Parse(data)
	if (err1 == nil) != (err2 == nil) || (err1 == nil && !reflect.DeepEqual(grid1, grid2)) {
		t.Fatalf("xlsx.Parse non-deterministic")
	}
	_, errOpen := statement.Open(data)
	checkReadableError(t, "xlsx statement.Open", errOpen)
	_, errAny := statement.ParseAny(bytes.NewReader(data), 2)
	checkReadableError(t, "xlsx statement.ParseAny", errAny)
	checkElapsed(t, "XLSX", started, parseTimeLimit)
}

func checkDOCXInput(t *testing.T, data []byte) {
	t.Helper()
	if len(data) > maxFuzzInput {
		return
	}
	started := time.Now()
	grid1, err1 := docx.ParseTables(data)
	checkReadableError(t, "docx.ParseTables", err1)
	grid2, err2 := docx.ParseTables(data)
	if (err1 == nil) != (err2 == nil) || (err1 == nil && !reflect.DeepEqual(grid1, grid2)) {
		t.Fatalf("docx.ParseTables non-deterministic")
	}
	_, errOpen := statement.Open(data)
	checkReadableError(t, "docx statement.Open", errOpen)
	_, errAny := statement.ParseAny(bytes.NewReader(data), 2)
	checkReadableError(t, "docx statement.ParseAny", errAny)
	checkElapsed(t, "DOCX", started, parseTimeLimit)
}

func checkPDFInput(t *testing.T, data []byte) {
	t.Helper()
	if len(data) > maxFuzzInput {
		return
	}
	started := time.Now()
	txt1, err1 := pdftext.ExtractText(data)
	checkReadableError(t, "pdftext.ExtractText", err1)
	txt2, err2 := pdftext.ExtractText(data)
	if (err1 == nil) != (err2 == nil) || (err1 == nil && txt1 != txt2) {
		t.Fatalf("pdftext.ExtractText non-deterministic")
	}
	_, errOpen := statement.Open(data)
	checkReadableError(t, "pdf statement.Open", errOpen)
	_, errAny := statement.ParseAny(bytes.NewReader(data), 2)
	checkReadableError(t, "pdf statement.ParseAny", errAny)
	checkElapsed(t, "PDF", started, parseTimeLimit)
}

func FuzzCSV(f *testing.F) {
	for _, seed := range csvCorpus {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, data []byte) { checkCSVInput(t, data) })
}

func FuzzOFXAndQFX(f *testing.F) {
	for _, seed := range append(append([][]byte(nil), ofxCorpus...), qfxCorpus...) {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, data []byte) { checkOFXQFXInput(t, "OFX/QFX", data) })
}

func FuzzExcelXLSX(f *testing.F) {
	f.Add(makeXLSXSeed())
	f.Add([]byte("PK\x03\x04\x14\x00\x00\x00\x00\x00\x00\x00\x00\x00\x00\x00\x00\x00\x00\x00\x00\x00\x00\x00\x00\x00\x03\x00\x00\x00xl/"))
	f.Add([]byte("PK\x03\x04truncated"))
	f.Fuzz(func(t *testing.T, data []byte) { checkXLSXInput(t, data) })
}

func FuzzWordDOCX(f *testing.F) {
	f.Add(makeDOCXSeed())
	f.Add([]byte("PK\x03\x04\x14\x00\x00\x00\x00\x00\x00\x00\x00\x00\x00\x00\x00\x00\x00\x00\x00\x00\x00\x00\x00\x00\x05\x00\x00\x00word/"))
	f.Add([]byte("PK\x03\x04truncated"))
	f.Fuzz(func(t *testing.T, data []byte) { checkDOCXInput(t, data) })
}

func FuzzPDF(f *testing.F) {
	f.Add(makePDFSeed())
	f.Add([]byte("%PDF-1.7\n1 0 obj << /Encrypt 2 0 R >> endobj\n%%EOF"))
	f.Add([]byte("%PDF-1.4\nstream\n" + strings.Repeat("(", 512) + "\nendstream"))
	f.Fuzz(func(t *testing.T, data []byte) { checkPDFInput(t, data) })
}

func TestFuzzDocumentsDeterministic(t *testing.T) {
	rng, iters := fuzzConfig(t, 64)
	xlsxCorpus := [][]byte{makeXLSXSeed(), []byte("PK\x03\x04truncated")}
	docxCorpus := [][]byte{makeDOCXSeed(), []byte("PK\x03\x04truncated")}
	pdfCorpus := [][]byte{makePDFSeed(), []byte("%PDF-1.4\n1 0 obj << >> endobj\n%%EOF")}

	t.Run("CSV", func(t *testing.T) {
		for _, seed := range csvCorpus {
			checkCSVInput(t, seed)
		}
		for range iters {
			checkCSVInput(t, mutateBytes(rng, csvCorpus))
		}
		// Exact amount size and sign preservation across generated CSV statements.
		for range max(16, iters/4) {
			want := randomSignedMinor(rng)
			amtStr := money.FormatMinor(want, 2)
			raw := []byte(fmt.Sprintf("Date,Description,Amount\n2026-03-10,Merchant,%s\n", amtStr))
			rows, err := statement.ParseAny(bytes.NewReader(raw), 2)
			if err != nil || len(rows) != 1 || rows[0].Amount != want {
				t.Fatalf("CSV amount %s -> rows=%+v err=%v, want %d", amtStr, rows, err, want)
			}
			txns, err := store.TransactionsFromCSV(raw, "USD", nil)
			if err != nil || len(txns) != 1 || txns[0].Amount.Amount != want {
				t.Fatalf("store CSV amount %s -> txns=%+v err=%v, want %d", amtStr, txns, err, want)
			}
		}
	})

	t.Run("OFX", func(t *testing.T) {
		for _, seed := range ofxCorpus {
			checkOFXQFXInput(t, "OFX", seed)
		}
		for range iters {
			checkOFXQFXInput(t, "OFX", mutateBytes(rng, ofxCorpus))
		}
		// Exact amount size and sign preservation in OFX 1.x SGML and 2.x XML.
		for range max(16, iters/4) {
			want := randomSignedMinor(rng)
			amtStr := money.FormatMinor(want, 2)
			if rng.IntN(2) == 0 {
				amtStr = strings.Replace(amtStr, ".", ",", 1) // European decimal comma
			}
			raw := []byte(fmt.Sprintf("OFXHEADER:100\nDATA:OFXSGML\nVERSION:102\n\n<OFX><BANKMSGSRSV1><STMTTRNRS><STMTRS><CURDEF>USD<BANKTRANLIST><STMTTRN><DTPOSTED>20260310<TRNAMT>%s<FITID>f1<NAME>Shop</STMTTRN></BANKTRANLIST></STMTRS></STMTTRNRS></BANKMSGSRSV1></OFX>", amtStr))
			rows, err := ofx.Parse(bytes.NewReader(raw), 2)
			if err != nil || len(rows) != 1 || rows[0].Amount != want {
				t.Fatalf("OFX amount %s -> rows=%+v err=%v, want %d", amtStr, rows, err, want)
			}
			anyRows, err := statement.ParseAny(bytes.NewReader(raw), 2)
			if err != nil || len(anyRows) != 1 || anyRows[0].Amount != want {
				t.Fatalf("OFX ParseAny amount %s -> rows=%+v err=%v, want %d", amtStr, anyRows, err, want)
			}
		}
	})

	t.Run("QFX", func(t *testing.T) {
		for _, seed := range qfxCorpus {
			checkOFXQFXInput(t, "QFX", seed)
		}
		for range iters {
			checkOFXQFXInput(t, "QFX", mutateBytes(rng, qfxCorpus))
		}
		// Exact amount size and sign preservation in QFX credit-card statements.
		for range max(16, iters/4) {
			want := randomSignedMinor(rng)
			amtStr := money.FormatMinor(want, 2)
			raw := []byte(fmt.Sprintf("OFXHEADER:100\nDATA:OFXSGML\nVERSION:102\n\n<OFX><SIGNONMSGSRSV1><SONRS><INTU.BID>3000</SONRS></SIGNONMSGSRSV1><CREDITCARDMSGSRSV1><CCSTMTTRNRS><CCSTMTRS><CURDEF>USD<CCACCTFROM><ACCTID>9999</ACCTID></CCACCTFROM><BANKTRANLIST><STMTTRN><TRNTYPE>DEBIT</TRNTYPE><DTPOSTED>20260312</DTPOSTED><TRNAMT>%s</TRNAMT><FITID>q1</FITID><NAME>CardShop</NAME></STMTTRN></BANKTRANLIST></CCSTMTRS></CCSTMTTRNRS></CREDITCARDMSGSRSV1></OFX>", amtStr))
			rows, err := ofx.Parse(bytes.NewReader(raw), 2)
			if err != nil || len(rows) != 1 || rows[0].Amount != want {
				t.Fatalf("QFX amount %s -> rows=%+v err=%v, want %d", amtStr, rows, err, want)
			}
			anyRows, err := statement.ParseAny(bytes.NewReader(raw), 2)
			if err != nil || len(anyRows) != 1 || anyRows[0].Amount != want {
				t.Fatalf("QFX ParseAny amount %s -> rows=%+v err=%v, want %d", amtStr, anyRows, err, want)
			}
		}
	})

	t.Run("Excel_XLSX", func(t *testing.T) {
		for _, seed := range xlsxCorpus {
			checkXLSXInput(t, seed)
		}
		for range iters {
			checkXLSXInput(t, mutateBytes(rng, xlsxCorpus))
		}
		// Exact amount size and sign preservation through XLSX binary-float normalization.
		for range max(16, iters/4) {
			want := randomSignedMinor(rng)
			amtStr := money.FormatMinor(want, 2)
			raw := makeXLSXWithAmount(amtStr)
			rows, err := statement.ParseAny(bytes.NewReader(raw), 2)
			if err != nil || len(rows) != 1 || rows[0].Amount != want {
				t.Fatalf("XLSX amount %s -> rows=%+v err=%v, want %d", amtStr, rows, err, want)
			}
		}
	})

	t.Run("Word_DOCX", func(t *testing.T) {
		for _, seed := range docxCorpus {
			checkDOCXInput(t, seed)
		}
		for range iters {
			checkDOCXInput(t, mutateBytes(rng, docxCorpus))
		}
		// Exact amount size and sign preservation through DOCX tables.
		for range max(16, iters/4) {
			want := randomSignedMinor(rng)
			amtStr := money.FormatMinor(want, 2)
			raw := makeDOCXWithAmount(amtStr)
			rows, err := statement.ParseAny(bytes.NewReader(raw), 2)
			if err != nil || len(rows) != 1 || rows[0].Amount != want {
				t.Fatalf("DOCX amount %s -> rows=%+v err=%v, want %d", amtStr, rows, err, want)
			}
		}
	})

	t.Run("PDF", func(t *testing.T) {
		for _, seed := range pdfCorpus {
			checkPDFInput(t, seed)
		}
		for range iters {
			checkPDFInput(t, mutateBytes(rng, pdfCorpus))
		}
		// Exact amount size and sign preservation through FlateDecode PDF streams.
		for range max(16, iters/4) {
			want := randomSignedMinor(rng)
			amtStr := money.FormatMinor(want, 2)
			raw := makePDFWithAmount(amtStr)
			rows, err := statement.ParseAny(bytes.NewReader(raw), 2)
			if err != nil || len(rows) != 1 || rows[0].Amount != want {
				t.Fatalf("PDF amount %s -> rows=%+v err=%v, want %d", amtStr, rows, err, want)
			}
		}
	})
}
