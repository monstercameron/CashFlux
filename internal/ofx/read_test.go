// SPDX-License-Identifier: MIT

package ofx

import (
	"errors"
	"strings"
	"testing"
	"time"
)

// Banks write the older kind with every tag on a line of its own or with a whole transaction on one.
func TestEveryTransactionIsReadHoweverTheTagsAreSpread(t *testing.T) {
	file := `OFXHEADER:100
DATA:OFXSGML
<OFX><BANKMSGSRSV1><STMTTRNRS><STMTRS><CURDEF>USD<BANKACCTFROM><BANKID>1<ACCTID>CHK-1<ACCTTYPE>CHECKING</BANKACCTFROM>
<BANKTRANLIST><DTSTART>20261201<DTEND>20261231
<STMTTRN><TRNTYPE>DEBIT<DTPOSTED>20261203<TRNAMT>-5.50<FITID>a1<NAME>SQ *BLUE BOTTLE 123</STMTTRN>
<STMTTRN><TRNTYPE>DEBIT<DTPOSTED>20261205120000.000[-5:EST]<TRNAMT>-1200,00<FITID>a2<NAME>RENT<MEMO>December</STMTTRN>
<STMTTRN><TRNTYPE>XFER<DTPOSTED>20261206<TRNAMT>-20.00<FITID>a3<PAYEE><NAME>AT&amp;T<CITY>Dallas</PAYEE><BANKACCTTO><ACCTID>SAV-9</BANKACCTTO></STMTTRN>
</BANKTRANLIST><LEDGERBAL><BALAMT>2491.10<DTASOF>20261231</LEDGERBAL><AVAILBAL><BALAMT>9.99<DTASOF>20260101</AVAILBAL></STMTRS></STMTTRNRS></BANKMSGSRSV1></OFX>`
	got, err := ParseDetailed(strings.NewReader(file), 2)
	if err != nil {
		t.Fatal(err)
	}
	day := func(d int) time.Time { return time.Date(2026, 12, d, 0, 0, 0, 0, time.UTC) }
	want := []Row{
		{day(3), "SQ *BLUE BOTTLE 123", -550, "a1", "CHK-1"},
		{day(5), "RENT", -120000, "a2", "CHK-1"},
		{day(6), "AT&T", -2000, "a3", "CHK-1"},
	}
	if len(got.Rows) != len(want) || len(got.Errors) != 0 {
		t.Fatalf("read %+v, errors %v", got.Rows, got.Errors)
	}
	for i := range want {
		if got.Rows[i] != want[i] {
			t.Errorf("transaction %d is %+v, want %+v", i+1, got.Rows[i], want[i])
		}
	}
	if !got.HasClosingBalance || got.ClosingBalanceMinor != 249110 || !got.ClosingBalanceAsOf.Equal(day(31)) {
		t.Errorf("closing balance is %d on %v", got.ClosingBalanceMinor, got.ClosingBalanceAsOf)
	}
	if !got.StatementStart.Equal(day(1)) || !got.StatementEnd.Equal(day(31)) {
		t.Errorf("the statement is from %v to %v", got.StatementStart, got.StatementEnd)
	}
}

func TestTwoAccountsOfAnOlderFileStayApart(t *testing.T) {
	part := func(account, id string) string {
		return "<STMTRS><BANKACCTFROM><ACCTID>" + account + "</BANKACCTFROM><BANKTRANLIST><STMTTRN><DTPOSTED>20260701<TRNAMT>-20.00<FITID>" + id + "<NAME>Coffee</STMTTRN></BANKTRANLIST></STMTRS>"
	}
	header := "OFXHEADER:100\n<OFX>"
	if got, err := ParseDetailed(strings.NewReader(header+part("CHK", "1")+part("SAV", "2")+"</OFX>"), 2); err == nil || len(got.Accounts) != 2 {
		t.Errorf("two accounts became one: %+v", got)
	}
	statements, err := Read(header + part("CHK", "1") + part("SAV", "2") + part("CHK", "3") + "</OFX>")
	if err != nil || len(statements) != 2 {
		t.Fatalf("read %+v, %v", statements, err)
	}
	for _, s := range statements {
		if want := map[string]int{"CHK": 2, "SAV": 1}[s.AccountID]; len(s.Transactions) != want {
			t.Errorf("%s has %d transactions, want %d", s.AccountID, len(s.Transactions), want)
		}
	}
}

func TestFilesThatEndTooEarly(t *testing.T) {
	first := "OFXHEADER:100\n<OFX><BANKMSGSRSV1><STMTTRNRS><STMTRS><BANKACCTFROM><ACCTID>CHK</BANKACCTFROM><BANKTRANLIST><DTEND>20260731<STMTTRN><DTPOSTED>20260701<TRNAMT>-20.00<NAME>Coffee"
	second := "</STMTTRN><STMTTRN><DTPOSTED>20260702<TRNAMT>-1200.50<NAME>Rent</STMTTRN>"
	end := "</BANKTRANLIST></STMTRS></STMTTRNRS></BANKMSGSRSV1></OFX>"
	for name, test := range map[string]struct {
		text  string
		lines int
		cut   bool
	}{
		"whole": {first + second + end, 2, false},
		// The older kind may leave out the end of a transaction.
		"whole, without the end of a transaction": {first + "<STMTTRN><DTPOSTED>20260702<TRNAMT>-1200.50<NAME>Rent" + end, 2, false},
		"whole, and the list is empty":            {"<OFX><STMTRS><BANKACCTFROM><ACCTID>CHK</BANKACCTFROM><BANKTRANLIST></BANKTRANLIST></STMTRS></OFX>", 0, false},
		"after a transaction":                     {first + "</STMTTRN>", 1, true},
		"inside the next tag":                     {first + "</STMTTRN><STMTT", 1, true},
		"inside an amount":                        {first + "</STMTTRN><STMTTRN><DTPOSTED>20260702<TRNAMT>-1200", 1, true},
		"after the list":                          {first + second + "</BANKTRANLIST>", 2, true},
		"inside the last tag":                     {first + second + end[:len(end)-1], 2, true},
	} {
		got, err := Read(test.text)
		if err != nil || len(got) != 1 || len(got[0].Transactions) != test.lines || got[0].Cut != test.cut {
			t.Errorf("%s: %+v, %v", name, got, err)
		}
		// The old page cannot ask about it.
		if _, err := ParseDetailed(strings.NewReader(test.text), 2); errors.Is(err, ErrDamaged) != test.cut {
			t.Errorf("%s: %v", name, err)
		}
	}
	if _, err := Read(first); !errors.Is(err, ErrDamaged) {
		t.Errorf("a file without one whole transaction gave %v", err)
	}
	other := strings.ReplaceAll(first, "CHK", "SAV")
	got, err := Read(first + second + "</BANKTRANLIST></STMTRS>" + other[strings.Index(other, "<STMTRS>"):] + "</STMTTRN>")
	if err != nil || len(got) != 2 || got[0].Cut || !got[1].Cut {
		t.Errorf("not only the last account ends too early: %+v, %v", got, err)
	}
	if _, err := Read("Date,Amount\n"); !errors.Is(err, ErrFormat) {
		t.Errorf("a table gave %v", err)
	}
}

// Whatever a file holds, every whole transaction in it comes out, and reading never crashes.
func FuzzRead(f *testing.F) {
	f.Add("OFXHEADER:100\n<OFX><STMTTRN><DTPOSTED>20260701<TRNAMT>-20.00<NAME>Coffee</STMTTRN></OFX>")
	f.Add(`<?xml version="1.0"?><OFX><STMTRS><STMTTRN><NAME><![CDATA[A <b>]]></NAME></STMTTRN></STMTRS></OFX>`)
	f.Add("<OFX></ OFX ><STMTTRN></bankacctlıst>")
	f.Fuzz(func(t *testing.T, text string) {
		statements, err := Read(text)
		if err != nil {
			return
		}
		got := 0
		for _, s := range statements {
			got += len(s.Transactions)
			if s.Cut {
				got++ // The last one may not be whole.
			}
		}
		if want := strings.Count(text, "<STMTTRN>"); got < want && !strings.Contains(text, "<!") && !strings.Contains(text, "<?") {
			t.Errorf("%d transactions of %d", got, want)
		}
		_, _ = ParseDetailed(strings.NewReader(text), 2)
	})
}
