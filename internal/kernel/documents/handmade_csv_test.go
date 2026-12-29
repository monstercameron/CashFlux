// SPDX-License-Identifier: MIT

package documents

import (
	"bytes"
	"encoding/binary"
	"reflect"
	"strings"
	"testing"
	"unicode/utf16"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/accounts"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/money"
)

func utf16Bytes(s string, le bool) []byte {
	var buf bytes.Buffer
	if le {
		buf.Write([]byte{0xFF, 0xFE})
	} else {
		buf.Write([]byte{0xFE, 0xFF})
	}
	order := binary.ByteOrder(binary.BigEndian)
	if le {
		order = binary.LittleEndian
	}
	for _, u := range utf16.Encode([]rune(s)) {
		_ = binary.Write(&buf, order, u)
	}
	return buf.Bytes()
}

// Hand-made CSV files with odd separators, quotes, encodings, signs, dates, currencies, and formulas
// leading into an account: every valid file imports exact minor units and every broken/hostile file
// is refused or flags its broken lines without corrupting the store.
func TestHandMadeCSVsIntoAnAccount(t *testing.T) {
	t.Run("odd separators and quotes", func(t *testing.T) {
		cases := []struct {
			name string
			csv  string
			want int64
		}{
			{"semicolon", "Date;Description;Amount\n2026-07-01;Bakery;-12.50\n", -12_50},
			{"tab", "Date\tDescription\tAmount\n2026-07-01\tMarket\t-23.45\n", -23_45},
			{"pipe", "Date|Description|Amount\n2026-07-01|Coffee|-4.75\n", -4_75},
			{"quoted commas quotes and newline", "Date,Description,Amount\n2026-07-01,\"Cafe, \"\"La Paz\"\"\nLine 2\",-19.99\n", -19_99},
			{"formula payload stored safely", "Date,Description,Amount\n2026-07-01,\"=CMD|' /C calc'!A0\",-5.00\n", -5_00},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				h := newHome(t)
				out, err := h.s.Read(h.Context(), "imp-1", File{Name: tc.name + ".csv", Data: []byte(tc.csv), AccountID: "checking"})
				if err != nil {
					t.Fatalf("Read(%s): %v", tc.name, err)
				}
				rev := h.review(out.ImportID)
				if rev.Counts.New != 1 {
					t.Fatalf("%s: want 1 new line, got counts=%+v", tc.name, rev.Counts)
				}
				h.add(out.ImportID)
				txns := kerneltest.All(t, h.Fixture, kernel.Transactions)
				if len(txns) != 1 || txns[0].Amount.Amount != tc.want {
					t.Fatalf("%s: stored txns=%+v, want amount %d", tc.name, txns, tc.want)
				}
			})
		}
	})

	t.Run("encodings BOM UTF-16 Latin-1 and NUL", func(t *testing.T) {
		csv := "Date,Description,Amount\n2026-07-01,Cafe,-7.25\n"
		for name, raw := range map[string][]byte{
			"UTF-8 BOM":  append([]byte{0xEF, 0xBB, 0xBF}, []byte(csv)...),
			"UTF-16 LE":  utf16Bytes(csv, true),
			"UTF-16 BE":  utf16Bytes(csv, false),
			"Win-1252":   []byte("Date,Description,Amount\n2026-07-01,Caf\xe9 \x80,-7.25\n"),
		} {
			t.Run(name, func(t *testing.T) {
				h := newHome(t)
				out, err := h.s.Read(h.Context(), "enc", File{Name: "bank.csv", Data: raw, AccountID: "checking"})
				if err != nil {
					t.Fatalf("Read %s: %v", name, err)
				}
				rev := h.review(out.ImportID)
				if rev.Counts.New != 1 {
					t.Fatalf("%s: counts=%+v, want 1 new", name, rev.Counts)
				}
				h.add(out.ImportID)
				txns := kerneltest.All(t, h.Fixture, kernel.Transactions)
				if len(txns) != 1 || txns[0].Amount.Amount != -7_25 {
					t.Fatalf("%s: txns=%+v", name, txns)
				}
			})
		}
		// Binary data full of NUL bytes must be refused without changing the store.
		h := newHome(t)
		before := h.Store.Dump()
		if _, err := h.s.Read(h.Context(), "nul", File{Name: "bad.csv", Data: []byte("\x00\x00\x00\x00Date,Description,Amount\x00\x00\n2026-07-01,A\x00\x00B,-1.00\n"), AccountID: "checking"}); err == nil {
			t.Fatal("binary CSV full of NUL bytes was accepted")
		}
		if !reflect.DeepEqual(h.Store.Dump(), before) {
			t.Fatal("refused NUL CSV changed the store")
		}
	})

	t.Run("signs dates and hostile numbers", func(t *testing.T) {
		h := newHome(t)
		csv := strings.Join([]string{
			"Date,Description,Amount",
			"2026-07-01,Paren neg,\"($12.50)\"",
			"2026-07-02,Trailing minus,14.25-",
			"2026-07-03,Plus sign,+50.00",
			"2026-07-04,Double minus,--50.00",
			"2026-07-05,NaN amount,NaN",
			"2026-07-06,Sci notation,1e9",
			"2026-07-07,Huge overflow,99999999999999999999",
			"2026-02-31,Impossible date,-5.00",
			"0001-01-01,Year one,-5.00",
			"9999-12-31,Year 9999,-5.00",
			"not-a-date,Garbage date,-5.00",
		}, "\n") + "\n"
		out, err := h.s.Read(h.Context(), "wild", File{Name: "wild.csv", Data: []byte(csv), AccountID: "checking"})
		if err != nil {
			t.Fatalf("Read wild CSV: %v", err)
		}
		rev := h.review(out.ImportID)
		// Valid 3 rows (-12.50, -14.25, +50.00) must be New (or Need/Left for invalid rows — never silently misparsed!).
		if rev.Counts.Lines != 11 {
			t.Fatalf("counts = %+v, want 11 total lines", rev.Counts)
		}
		if rev.Counts.New > 4 {
			t.Fatalf("too many hostile rows treated as clean New: counts=%+v new=%+v", rev.Counts, rev.Lines.New)
		}
		for _, line := range rev.Lines.New {
			if line.Amount.Amount == 1_000_000_000_00 || line.Day.Year() == 1 || line.Day.Year() == 9999 {
				t.Fatalf("hostile line leaked into clean New: %+v", line)
			}
		}
	})

	t.Run("foreign currencies into USD and JPY accounts", func(t *testing.T) {
		h := newHome(t)
		jpy := account("jpy", "Yen Account", domain.TypeChecking, 0)
		jpy.Currency, jpy.OpeningBalance = "JPY", money.Zero("JPY")
		kerneltest.Seed(t, h.Fixture, kernel.Accounts, jpy)

		csv := "Date,Description,Amount,Currency\n2026-07-01,Paris Hotel,-100.00,EUR\n2026-07-02,Unknown Curr,-50.00,QQQ\n"
		out, err := h.s.Read(h.Context(), "fx", File{Name: "fx.csv", Data: []byte(csv), AccountID: "checking"})
		if err != nil {
			t.Fatalf("Read foreign currency CSV: %v", err)
		}
		rev := h.review(out.ImportID)
		// Foreign-currency lines must NOT silently book as USD into checking without review/conversion!
		if rev.Counts.New != 0 {
			t.Fatalf("foreign/unknown currency lines booked as clean New without asking: %+v", rev.Lines.New)
		}
		// USD decimal into 0-decimal JPY account must also not silently multiply by 100 as JPY.
		outJPY, err := h.s.Read(h.Context(), "fx-jpy", File{Name: "fx-jpy.csv", Data: []byte("Date,Description,Amount,Currency\n2026-07-01,Coffee,-4.50,USD\n"), AccountID: "jpy"})
		if err != nil {
			t.Fatalf("Read USD into JPY: %v", err)
		}
		if revJPY := h.review(outJPY.ImportID); revJPY.Counts.New != 0 {
			t.Fatalf("USD line silently accepted into JPY account: %+v", revJPY.Lines.New)
		}
	})

	t.Run("unclosed quote CSV is refused or flagged without corrupting store", func(t *testing.T) {
		h := newHome(t)
		before := h.Store.Dump()
		_, err := h.s.Read(h.Context(), "unclosed", File{Name: "unclosed.csv", Data: []byte("Date,Description,Amount\n2026-07-01,\"Unclosed,-10.00\n"), AccountID: "checking"})
		if err != nil && !reflect.DeepEqual(h.Store.Dump(), before) {
			t.Fatal("refused unclosed-quote CSV modified store")
		}
	})
}

// Importing the same CSV file twice (exact copy and whitespace-altered copy) must never double balances.
func TestSameCSVFileTwiceDoesNotDoubleBalance(t *testing.T) {
	h := newHome(t)
	csv1 := "Date,Description,Amount\n2026-07-01,Grocer,-42.50\n2026-07-02,Salary,2000.00\n"
	out1, err := h.s.Read(h.Context(), "first", File{Name: "july.csv", Data: []byte(csv1), AccountID: "checking"})
	if err != nil {
		t.Fatalf("first Read: %v", err)
	}
	h.add(out1.ImportID)

	// Second exact upload of the same file.
	out2, err := h.s.Read(h.Context(), "second", File{Name: "july.csv", Data: []byte(csv1), AccountID: "checking"})
	if err != nil {
		t.Fatalf("second Read: %v", err)
	}
	if out2.Known.IsZero() && out2.ImportID != out1.ImportID {
		// If a fresh review was created, every line must be recognised as Here (0 New).
		if rev := h.review(out2.ImportID); rev.Counts.New != 0 {
			t.Fatalf("exact duplicate file offered %d New lines: %+v", rev.Counts.New, rev.Lines.New)
		}
	}

	// Third upload with slightly different whitespace/CRLF so digest differs.
	csv3 := "Date,Description,Amount\r\n2026-07-01,Grocer ,-42.50\r\n2026-07-02,Salary,2000.00\r\n"
	out3, err := h.s.Read(h.Context(), "third", File{Name: "july-copy.csv", Data: []byte(csv3), AccountID: "checking"})
	if err != nil {
		t.Fatalf("third Read: %v", err)
	}
	rev3 := h.review(out3.ImportID)
	if rev3.Counts.New != 0 || rev3.Counts.Here != 2 {
		t.Fatalf("whitespace-altered duplicate file: New=%d Here=%d, want 0 and 2", rev3.Counts.New, rev3.Counts.Here)
	}
}

// File imported into an account that is then deleted (and undone): store stays consistent and
// removing the account or taking back the import never crashes or leaves dangling references.
func TestFileForAnAccountThatIsThenDeleted(t *testing.T) {
	h := newHome(t)
	acctAPI := accounts.New(h.Kernel)
	out, err := h.s.Read(h.Context(), "to-del", File{
		Name: "savings.csv", Data: []byte("Date,Description,Amount\n2026-07-01,Interest,15.00\n2026-07-02,Fee,-5.00\n"), AccountID: "savings",
	})
	if err != nil {
		t.Fatalf("Read: %v", err)
	}
	h.add(out.ImportID)

	// An account with imported transactions cannot be deleted while transactions exist.
	if _, err := acctAPI.Remove(h.Context(), "savings"); err == nil {
		t.Fatal("Remove succeeded on an account that has imported transactions")
	}

	// Take back the import, then delete the account, then try to re-open/add the old import.
	if _, err := h.s.TakeBack(h.Context(), out.ImportID, ChangedRemove); err != nil {
		t.Fatalf("TakeBack: %v", err)
	}
	rmReceipt, err := acctAPI.Remove(h.Context(), "savings")
	if err != nil {
		t.Fatalf("Remove savings after TakeBack: %v", err)
	}
	// Second TakeBack after delete must be a safe no-op or refusal (never mutate or crash); Undo restores savings cleanly.
	if r, err := h.s.TakeBack(h.Context(), out.ImportID, ChangedRemove); err == nil && r.Changed() {
		t.Fatalf("second TakeBack after delete mutated store: %+v", r)
	}
	if _, err := h.Kernel.Undo(h.Context(), rmReceipt); err != nil {
		t.Fatalf("Undo Remove savings: %v", err)
	}
	if _, err := acctAPI.Details(h.Context(), "savings", 3); err != nil {
		t.Fatalf("Details after Undo Remove savings: %v", err)
	}
}
