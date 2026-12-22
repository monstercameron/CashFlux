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

func TestFilesThatEndTooEarlyAreRefused(t *testing.T) {
	whole := "OFXHEADER:100\n<OFX><STMTRS><BANKTRANLIST><STMTTRN><DTPOSTED>20260701<TRNAMT>-20.00<NAME>Coffee</STMTTRN><STMTTRN><DTPOSTED>20260702<TRNAMT>-1200"
	if _, err := Read(whole); !errors.Is(err, ErrDamaged) {
		t.Errorf("a file that ends inside a transaction gave %v", err)
	}
	if _, err := Read("Date,Amount\n"); !errors.Is(err, ErrFormat) {
		t.Errorf("a table gave %v", err)
	}
}

// Whatever a file holds, every transaction in it comes out, and reading never crashes.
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
		}
		if want := strings.Count(text, "<STMTTRN>"); got < want && !strings.Contains(text, "<!") && !strings.Contains(text, "<?") {
			t.Errorf("%d transactions of %d", got, want)
		}
		_, _ = ParseDetailed(strings.NewReader(text), 2)
	})
}
