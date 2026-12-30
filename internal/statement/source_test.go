// SPDX-License-Identifier: MIT

package statement

import (
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/currency"
)

type said struct {
	day, text string
	amount    int64
	flaw      Flaw
}

func read(t *testing.T, text string, decimals int) ([]said, Doubts) {
	t.Helper()
	s, err := Open([]byte(text))
	if err != nil {
		t.Fatal(err)
	}
	r, doubts := s.Settle(decimals)
	var out []said
	for _, line := range s.Read(r, decimals) {
		day := ""
		if !line.Day.IsZero() {
			day = line.Day.Format(time.DateOnly)
		}
		out = append(out, said{day, line.Text, line.Amount, line.Flaw})
	}
	return out, doubts
}

func TestReadingATable(t *testing.T) {
	for name, tc := range map[string]struct {
		text     string
		decimals int
		want     []said
		open     Doubts
	}{
		"plain": {"Date,Description,Amount\n2026-06-15,Market,-45.10\n2026-06-16,Pay,\"1,200.00\"\n", 2,
			[]said{{"2026-06-15", "Market", -4510, ""}, {"2026-06-16", "Pay", 120000, ""}}, Doubts{}},
		"German": {"Kontonummer;DE00\n\nBuchungstag;Verwendungszweck;Betrag;Saldo\n15.06.2026;Markt;-45,10;1.000,00\n03.06.2026;Gehalt;1.200,00;2.200,00\n", 2,
			[]said{{"2026-06-15", "Markt", -4510, ""}, {"2026-06-03", "Gehalt", 120000, ""}}, Doubts{}},
		"yen": {"Date,Description,Amount\n2026-06-15,Ramen,\"-1,200\"\n", 0, []said{{"2026-06-15", "Ramen", -1200, ""}}, Doubts{}},
		"three decimals": {"Date,Description,Amount\n2026-06-15,Cafe,-1.250\n2026-06-16,Cafe,-0.750\n", 3,
			[]said{{"2026-06-15", "Cafe", -1250, ""}, {"2026-06-16", "Cafe", -750, ""}}, Doubts{Decimal: Doubt{Example: "-1.250", Settled: true}}},
		"three decimals with space thousands and comma decimal": {"Date;Description;Amount\n2026-06-15;Rent;-1 234,500\n2026-06-16;Cafe;-50,250\n", 3,
			[]said{{"2026-06-15", "Rent", -1234500, ""}, {"2026-06-16", "Cafe", -50250, ""}}, Doubts{Decimal: Doubt{Example: "-50,250", Settled: true}}},
		"three decimals with apostrophe thousands and comma decimal": {"Date;Description;Amount\n2026-06-15;Rent;-1'234,500\n2026-06-16;Cafe;-50,250\n", 3,
			[]said{{"2026-06-15", "Rent", -1234500, ""}, {"2026-06-16", "Cafe", -50250, ""}}, Doubts{Decimal: Doubt{Example: "-50,250", Settled: true}}},
		"three decimals with apostrophe thousands and dot decimal": {"Date;Description;Amount\n2026-06-15;Rent;-1'234.500\n2026-06-16;Cafe;-50.250\n", 3,
			[]said{{"2026-06-15", "Rent", -1234500, ""}, {"2026-06-16", "Cafe", -50250, ""}}, Doubts{Decimal: Doubt{Example: "-50.250", Settled: true}}},
		"three decimals with unicode minus joiner": {"Date;Description;Amount\n2026-06-15;Rent;\u2212\u20601,250\n2026-06-16;Cafe;\u2212\u20600,750\n", 3,
			[]said{{"2026-06-15", "Rent", -1250, ""}, {"2026-06-16", "Cafe", -750, ""}}, Doubts{Decimal: Doubt{Example: "\u2212\u20601,250", Settled: true}}},
		"French NBSP euro and lowercase dr": {"Date;Description;Amount\n2026-06-15;Rent;1.250 dr\n2026-06-16;Cafe;1\u202f234,56\u00a0€ dr\n", 2,
			[]said{{"2026-06-15", "Rent", -125000, ""}, {"2026-06-16", "Cafe", -123456, ""}}, Doubts{Decimal: Doubt{Example: "1.250 dr", Settled: true}}},
		"no line is left out": {"Date,Description,Amount\n2026-06-15,Market,-45.10\nsoon,Rent,-900.00\n2026-06-17,Taxi,about 9\n2026-06-18,,-3.00\nTotal\n", 2,
			[]said{{"2026-06-15", "Market", -4510, ""}, {"", "Rent", -90000, BadDay}, {"2026-06-17", "Taxi", 0, BadAmount}, {"2026-06-18", "", -300, NoText}, {"", "", 0, TooShort}}, Doubts{}},
		"a day that can be two": {"Date,Description,Amount\n03/04/2026,Market,-45.10\n", 2, []said{{"2026-03-04", "Market", -4510, ""}}, Doubts{Order: Doubt{Example: "03/04/2026"}}},
		"another day settles it": {"Date,Description,Amount\n03/04/2026,Market,-45.10\n25/04/2026,Rent,-9.00\n", 2,
			[]said{{"2026-04-03", "Market", -4510, ""}, {"2026-04-25", "Rent", -900, ""}}, Doubts{Order: Doubt{Example: "03/04/2026", Settled: true}}},
		"no signs": {"Date,Description,Amount\n2026-06-15,Market,45.10\n", 2, []said{{"2026-06-15", "Market", 4510, ""}}, Doubts{Sign: Doubt{Example: "45.10"}}},
		"a column with the direction": {"Date,Description,Amount,Type\n2026-06-15,Market,45.10,debit\n2026-06-16,Pay,9.00,credit\n", 2,
			[]said{{"2026-06-15", "Market", -4510, ""}, {"2026-06-16", "Pay", 900, ""}}, Doubts{}},
		"a kind beside signed amounts": {"Date,Description,Amount,Type\n2026-06-15,Market,-45.10,Sale\n2026-06-16,Correction,3.00,Fee\n", 2,
			[]said{{"2026-06-15", "Market", -4510, ""}, {"2026-06-16", "Correction", 300, ""}}, Doubts{}},
		"out and in": {"Date,Description,Debit,Credit\n2026-06-15,Market,45.10,\n2026-06-16,Pay,,9.00\n2026-06-17,Taken back,-5.00,\n2026-06-18,Both,1.00,2.00\n", 2,
			[]said{{"2026-06-15", "Market", -4510, ""}, {"2026-06-16", "Pay", 900, ""}, {"2026-06-17", "Taken back", 500, ""}, {"2026-06-18", "Both", 0, BadAmount}}, Doubts{}},
		"out is written with a minus": {"Date,Description,Debit,Credit\n2026-06-15,Market,-45.10,0.00\n2026-06-16,Pay,0.00,9.00\n", 2,
			[]said{{"2026-06-15", "Market", -4510, ""}, {"2026-06-16", "Pay", 900, ""}}, Doubts{}},
		"one column for both": {"Date,Description,Debit/Credit\n2026-06-15,Market,-45.10\n", 2, []said{{"2026-06-15", "Market", -4510, ""}}, Doubts{}},
		"no header":           {"2026-06-15,Market,-45.10\n2026-06-16,Pay,9.00\n", 2, []said{{"2026-06-15", "Market", -4510, ""}, {"2026-06-16", "Pay", 900, ""}}, Doubts{}},
		"a text over two lines": {"Date,Description,Amount\n2026-06-15,\"Market\nstore 12\",-45.10\n2026-06-16,Pay,9.00\n", 2,
			[]said{{"2026-06-15", "Market store 12", -4510, ""}, {"2026-06-16", "Pay", 900, ""}}, Doubts{}},
		"a quote that never ends": {"Date,Description,Amount\n2026-06-15,Bolt 3\" long,-45.10\n2026-06-16,Pay,9.00\n", 2,
			[]said{{"2026-06-15", "Bolt 3\" long", -4510, ""}, {"2026-06-16", "Pay", 900, ""}}, Doubts{}},
		"a printed statement": {"Statement 06/01/2026 to 06/30/2026\nOpening balance 1,000.00\n06/15 06/16 MARKET 12 -45.10 954.90\n06/16 PAY 9.00 963.90\n12/30 LATE -1.00\n", 2,
			[]said{{"2026-06-15", "MARKET 12", -4510, ""}, {"2026-06-16", "PAY", 900, ""}, {"2025-12-30", "LATE", -100, ""}}, Doubts{}},
	} {
		t.Run(name, func(t *testing.T) {
			got, doubts := read(t, tc.text, tc.decimals)
			if !slices.Equal(got, tc.want) {
				t.Errorf("got  %v\nwant %v", got, tc.want)
			}
			for _, d := range []*Doubt{&doubts.Order, &doubts.Decimal, &doubts.Sign} {
				if d.Example == "" {
					*d = Doubt{} // There is nothing to settle.
				}
			}
			if doubts.Order != tc.open.Order || doubts.Decimal != tc.open.Decimal || doubts.Sign != tc.open.Sign {
				t.Errorf("doubts %+v, want %+v", doubts, tc.open)
			}
		})
	}
}

func TestAPaymentIsMoneyInOnlyOnACard(t *testing.T) {
	s, err := Open([]byte("Date,Description,Amount,Type\n2026-06-15,Market,45.10,Sale\n2026-06-16,Thank you,9.00,Payment\n"))
	if err != nil {
		t.Fatal(err)
	}
	r, _ := s.Settle(2)
	if got := s.Read(r, 2); got[1].Amount != -900 {
		t.Errorf("on an account: %d", got[1].Amount)
	}
	r.Card = true
	if got := s.Read(r, 2); got[0].Amount != -4510 || got[1].Amount != 900 {
		t.Errorf("on a card: %d, %d", got[0].Amount, got[1].Amount)
	}
}

func TestAFileThatWritesSpendingWithoutMinus(t *testing.T) {
	s, err := Open([]byte("Date,Description,Amount\n2026-06-15,Market,45.10\n"))
	if err != nil {
		t.Fatal(err)
	}
	r, _ := s.Settle(2)
	r.Turned = true
	if got := s.Read(r, 2); got[0].Amount != -4510 {
		t.Errorf("got %d", got[0].Amount)
	}
}

func TestWhyAFileCannotBeOpened(t *testing.T) {
	for name, tc := range map[string]struct {
		data string
		want error
	}{
		"nothing":              {" \n\n", ErrEmpty},
		"only names":           {"Date,Description,Amount\n", ErrEmpty},
		"a photo":              {"\xff\xd8\xff\xe0 more", ErrPicture},
		"old Excel":            {"\xD0\xCF\x11\xE0\xA1\xB1\x1A\xE1", ErrLocked},
		"a backup":             {`{"accounts":[],"transactions":[]}`, ErrBackup},
		"other JSON":           {`{"a":1}`, ErrKind},
		"a letter":             {"Dear all,\nsee you soon.\n", ErrKind},
		"binary":               {"abc\x00\x01\x02def", ErrKind},
		"one text without end": {"Date,Description,Amount\n2026-12-01," + strings.Repeat("x", 100_001) + ",-5\n", ErrDamaged},
		"a name without end":   {"OFXHEADER:100\n<OFX><STMTTRN><DTPOSTED>20261201<TRNAMT>-5<NAME>" + strings.Repeat("x", 100_001) + "</STMTTRN></OFX>", ErrDamaged},
		"damaged PDF":          {"%PDF-1.7 broken", ErrDamaged},
		"holdings":             {"Symbol,Shares,Price\nABC,10,3.50\n", ErrHoldings},
	} {
		if _, err := Open([]byte(tc.data)); !errors.Is(err, tc.want) {
			t.Errorf("%s: got %v, want %v", name, err, tc.want)
		}
	}
}

func TestFifteenDigits(t *testing.T) {
	for in, want := range map[string]string{
		"45.990000000000002": "45.99", "-0.10000000000000001": "-0.1", "1200": "1200", "4.5E1": "45", "1E+20": "100000000000000000000",
	} {
		if got, ok := fifteenDigits(in); !ok || got != want {
			t.Errorf("%s: got %q, %v, want %q", in, got, ok, want)
		}
	}
	for _, in := range []string{"", "abc", "1E999999999", "--1", "1,5"} {
		if got, ok := fifteenDigits(in); ok {
			t.Errorf("%q was read as %s", in, got)
		}
	}
}

func TestFilesThatEndTooEarly(t *testing.T) {
	head := "Date,Description,Amount,Category\n2026-06-15,Market,-45.10,Food\n"
	for text, cut := range map[string]bool{
		head:                                     false,
		head + "2026-06-16,Taxi,-9.00,Travel":    false,
		head + "2026-06-16,Taxi,-9":              true,
		head + "2026-06-16,Ta":                   true,
		head + "2026-0":                          true,
		head + "2026-06-16,\"Taxi, late":         true,
		head + "2026-06-16,Taxi,-9.00,\"Trav":    true,
		head + "2026-06-16,Pipe 12\",-9.00,Home": false,
		head + "2026-06-16,Taxi\n":               false, // The bank wrote it so.
		head + "Total,-45.10":                    false,
		head + "1 line":                          true,
		"Date,Description,Amount\n2026-06-16,Ta": true,
		"Date,Description,Amount,Note\n2026-06-15,Market,-45.10\n2026-06-16,Taxi,-9.00":    false,
		"2026-06-15,Market,-45.10\n2026-06-16,Taxi,-9.00\n2026-06-17,Bus,-3\n2026-06-18,B": true,
	} {
		got, err := Open([]byte(text))
		if err != nil || got.CutOff != cut {
			t.Errorf("%q: cut is %v, %v", text, got.CutOff, err)
		}
	}
}

func TestPrintedStatementInCurrencyWithoutCents(t *testing.T) {
	t.Run("JPY with thousands separators, running balances, and unreadable lines", func(t *testing.T) {
		text := strings.Join([]string{
			"Statement 06/01/2026 to 06/30/2026",
			"Opening balance 100,000",
			"06/15 06/16 MARKET 12 -1,200 98,800",
			"06/16 PAY 50,000 148,800",
			"06/17 TAX 2026 -5,000 143,800",
			"06/18 TRANSFER REF 987654 -¥3,500",
			"06/19 TAXI approx",
			"06/20 TRANSFER REF 987654",
			"06/21 CARD ENDING 4821",
		}, "\n") + "\n"
		s, err := OpenTextIn(text, "JPY", nil)
		if err != nil {
			t.Fatal(err)
		}
		r, _ := s.Settle(0)
		got := s.Read(r, 0)
		want := []said{
			{"2026-06-15", "MARKET 12", -1200, ""},
			{"2026-06-16", "PAY", 50000, ""},
			{"2026-06-17", "TAX 2026", -5000, ""},
			{"2026-06-18", "TRANSFER REF 987654", -3500, ""},
			{"2026-06-19", "TAXI approx", 0, BadAmount},
			{"2026-06-20", "TRANSFER REF 987654", 0, BadAmount},
			{"2026-06-21", "CARD ENDING 4821", 0, BadAmount},
		}
		if len(got) != len(want) {
			t.Fatalf("got %d lines, want %d: %+v", len(got), len(want), got)
		}
		for i, w := range want {
			day := ""
			if !got[i].Day.IsZero() {
				day = got[i].Day.Format(time.DateOnly)
			}
			actual := said{day, got[i].Text, got[i].Amount, got[i].Flaw}
			if actual != w {
				t.Errorf("line %d: got %+v, want %+v", i+1, actual, w)
			}
			if !slices.Equal(s.Cut(got[i].Raw), s.Lines[i].Cells) {
				t.Errorf("line %d: Cut(%q) = %q, want %q", i+1, got[i].Raw, s.Cut(got[i].Raw), s.Lines[i].Cells)
			}
		}
		if !got[0].HasBalance || got[0].Balance != 98800 || !got[1].HasBalance || got[1].Balance != 148800 || !got[2].HasBalance || got[2].Balance != 143800 {
			t.Errorf("balances not preserved: %+v, %+v, %+v", got[0], got[1], got[2])
		}
	})

	t.Run("JPY without thousands separators, with years and reference numbers", func(t *testing.T) {
		text := strings.Join([]string{
			"Statement 06/01/2026 to 06/30/2026",
			"06/15 RAMEN -1200 98800",
			"06/16 COFFEE 450",
			"06/17 BOOK 1980",
			"06/18 TAX 2026 -5000",
			"06/19 TRANSFER REF 987654 1200",
			"06/20 CARD 4821 ¥4599",
			"06/21 BUS 004821",
		}, "\n") + "\n"
		s, err := OpenTextIn(text, "JPY", nil)
		if err != nil {
			t.Fatal(err)
		}
		r, _ := s.Settle(0)
		got := s.Read(r, 0)
		want := []said{
			{"2026-06-15", "RAMEN", -1200, ""},
			{"2026-06-16", "COFFEE", 450, ""},
			{"2026-06-17", "BOOK", 1980, ""},
			{"2026-06-18", "TAX 2026", -5000, ""},
			{"2026-06-19", "TRANSFER REF 987654", 1200, ""},
			{"2026-06-20", "CARD 4821", 4599, ""},
			{"2026-06-21", "BUS 004821", 0, BadAmount},
		}
		if len(got) != len(want) {
			t.Fatalf("got %d lines, want %d: %+v", len(got), len(want), got)
		}
		for i, w := range want {
			day := ""
			if !got[i].Day.IsZero() {
				day = got[i].Day.Format(time.DateOnly)
			}
			actual := said{day, got[i].Text, got[i].Amount, got[i].Flaw}
			if actual != w {
				t.Errorf("line %d: got %+v, want %+v", i+1, actual, w)
			}
		}
		if !got[0].HasBalance || got[0].Balance != 98800 {
			t.Errorf("line 1 balance = (%d, %v), want (98800, true)", got[0].Balance, got[0].HasBalance)
		}
	})

	t.Run("KRW without decimals reads 12,000 as 12000; KRW with TwoDecimals behaves like cents", func(t *testing.T) {
		wholeText := strings.Join([]string{
			"Statement 06/01/2026 to 06/30/2026",
			"06/15 CAFE 12,000",
			"06/16 METRO -1,400",
			"06/17 CARD ENDING 4821",
		}, "\n") + "\n"
		s, err := OpenTextIn(wholeText, "KRW", nil)
		if err != nil {
			t.Fatal(err)
		}
		r, _ := s.Settle(0)
		got := s.Read(r, 0)
		wantWhole := []said{
			{"2026-06-15", "CAFE", 12000, ""},
			{"2026-06-16", "METRO", -1400, ""},
			{"2026-06-17", "CARD ENDING 4821", 0, BadAmount},
		}
		if len(got) != len(wantWhole) {
			t.Fatalf("KRW without decimals got %d lines, want %d: %+v", len(got), len(wantWhole), got)
		}
		for i, w := range wantWhole {
			day := ""
			if !got[i].Day.IsZero() {
				day = got[i].Day.Format(time.DateOnly)
			}
			actual := said{day, got[i].Text, got[i].Amount, got[i].Flaw}
			if actual != w {
				t.Errorf("KRW whole line %d: got %+v, want %+v", i+1, actual, w)
			}
		}

		legacy := currency.Units{"KRW"}
		// 12,000 is twelve thousand here as well, kept with cents. It never becomes 12.00.
		sWhole, err := OpenTextIn(wholeText, "KRW", legacy)
		if err != nil {
			t.Fatal(err)
		}
		rWhole, _ := sWhole.Settle(legacy.Decimals("KRW"))
		if got := sWhole.Read(rWhole, legacy.Decimals("KRW")); len(got) != 3 || got[0].Amount != 1200000 || got[1].Amount != -140000 || got[2].Flaw != BadAmount {
			t.Errorf("KRW with TwoDecimals read %+v", got)
		}

		centsText := strings.Join([]string{
			"Statement 06/01/2026 to 06/30/2026",
			"06/15 CAFE 12,000.00",
			"06/16 METRO -1,400.50",
			"06/17 ANNUAL FEE 2026",
		}, "\n") + "\n"
		sLegacy, err := OpenTextIn(centsText, "KRW", legacy)
		if err != nil {
			t.Fatal(err)
		}
		rLegacy, _ := sLegacy.Settle(legacy.Decimals("KRW"))
		gotLegacy := sLegacy.Read(rLegacy, legacy.Decimals("KRW"))
		wantLegacy := []said{
			{"2026-06-15", "CAFE", 1200000, ""},
			{"2026-06-16", "METRO", -140050, ""},
			{"2026-06-17", "ANNUAL FEE 2026", 0, BadAmount},
		}
		if len(gotLegacy) != len(wantLegacy) {
			t.Fatalf("KRW with TwoDecimals got %d lines, want %d: %+v", len(gotLegacy), len(wantLegacy), gotLegacy)
		}
		for i, w := range wantLegacy {
			day := ""
			if !gotLegacy[i].Day.IsZero() {
				day = gotLegacy[i].Day.Format(time.DateOnly)
			}
			actual := said{day, gotLegacy[i].Text, gotLegacy[i].Amount, gotLegacy[i].Flaw}
			if actual != w {
				t.Errorf("KRW TwoDecimals line %d: got %+v, want %+v", i+1, actual, w)
			}
		}
	})

	t.Run("unknown currency never guesses whole numbers, years, card endings or refs", func(t *testing.T) {
		for name, text := range map[string]string{
			"yen without currency": "Statement 06/01/2026 to 06/30/2026\n06/15 RAMEN -1,200\n06/16 COFFEE -450\n",
			"years and refs":       "06/15 ANNUAL REPORT 2026\n06/16 CARD ENDING 4821\n06/17 TRANSFER REF 987654\n",
		} {
			for _, code := range []string{"", "ZZZ", "USD"} {
				if _, err := OpenTextIn(text, code, nil); !errors.Is(err, ErrKind) {
					t.Errorf("%s (%q): got %v, want ErrKind", name, code, err)
				}
			}
		}
	})

	t.Run("USD printed lines read exactly as before and keep unreadable year or ref lines", func(t *testing.T) {
		text := strings.Join([]string{
			"Statement 06/01/2026 to 06/30/2026",
			"Opening balance 1,000.00",
			"06/15 06/16 MARKET 12 -45.10 954.90",
			"06/16 PAY 9.00 963.90",
			"06/17 RENT -1,200.00 10,800.00",
			"06/18 ANNUAL FEE 2026",
			"06/19 TRANSFER REF 987654",
			"12/30 LATE -1.00",
		}, "\n") + "\n"
		s, err := OpenTextIn(text, "USD", nil)
		if err != nil {
			t.Fatal(err)
		}
		r, _ := s.Settle(2)
		got := s.Read(r, 2)
		want := []said{
			{"2026-06-15", "MARKET 12", -4510, ""},
			{"2026-06-16", "PAY", 900, ""},
			{"2026-06-17", "RENT", -120000, ""},
			{"2026-06-18", "ANNUAL FEE 2026", 0, BadAmount},
			{"2026-06-19", "TRANSFER REF 987654", 0, BadAmount},
			{"2025-12-30", "LATE", -100, ""},
		}
		if len(got) != len(want) {
			t.Fatalf("got %d lines, want %d: %+v", len(got), len(want), got)
		}
		for i, w := range want {
			day := ""
			if !got[i].Day.IsZero() {
				day = got[i].Day.Format(time.DateOnly)
			}
			actual := said{day, got[i].Text, got[i].Amount, got[i].Flaw}
			if actual != w {
				t.Errorf("line %d: got %+v, want %+v", i+1, actual, w)
			}
		}
	})
}

// Every line of a file comes back, and a line that was kept can be cut again.
func FuzzOpen(f *testing.F) {
	for _, seed := range []string{
		"Date,Description,Amount\n2026-06-15,Market,-45.10\n", "Datum;Text;Betrag\n15.06.2026;Markt;-45,10\n",
		"a\t\"b\nc\t1.00\n", "06/15/2026 MARKET 45.10\n06/16 X 1.00", "<OFX><STMTTRN><TRNAMT>1</STMTTRN></OFX>", "|||\n1|2|3",
	} {
		f.Add([]byte(seed))
	}
	f.Fuzz(func(t *testing.T, data []byte) {
		s, err := Open(data)
		if err != nil {
			return
		}
		if len(s.Accounts) > 0 {
			for _, account := range s.Accounts {
				if got := ReadAccount(account, false, 2); len(got) != len(account.Transactions) {
					t.Fatalf("%d lines of %d", len(got), len(account.Transactions))
				}
			}
			return
		}
		r, _ := s.Settle(2)
		lines := s.Read(r, 2)
		if len(lines) != len(s.Lines) || len(lines) == 0 {
			t.Fatalf("%d lines of %d", len(lines), len(s.Lines))
		}
		for i, line := range lines {
			if line.Flaw == "" && (line.Day.IsZero() || !line.HasAmount || line.Text == "") {
				t.Fatalf("a line without a flaw lacks something: %+v", line)
			}
			if !s.Spreadsheet && !slices.Equal(s.Cut(line.Raw), s.Lines[i].Cells) {
				t.Fatalf("cut again %q gives %q, want %q", line.Raw, s.Cut(line.Raw), s.Lines[i].Cells)
			}
		}
		if s.Separator != 0 && strings.Count(string(data), "\n") > 0 && s.Lines[len(s.Lines)-1].Number > strings.Count(string(data), "\n")+strings.Count(string(data), "\r")+1 {
			t.Fatal("a line stands after the end of the file")
		}
	})
}
