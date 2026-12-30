// SPDX-License-Identifier: MIT

package statement

import (
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/xlsx"
)

func sheetOf(name string, rows ...[]string) xlsx.Sheet { return xlsx.Sheet{Name: name, Rows: rows} }

func TestAWorkbookIsReadWholeOrSaysWhatIsMissing(t *testing.T) {
	head := []string{"Date", "Description", "Amount"}
	august, september := sheetOf("August", head, []string{"46280", "RENT", "-900"}), sheetOf("September", head, []string{"46281", "TEA", "-4"}, []string{"46282", "BUS", "-1"})
	summary := sheetOf("Summary", []string{"Balance"}, []string{"100"}, nil)
	hidden := august
	hidden.Name, hidden.Hidden = "Old", true
	holdings := sheetOf("Shares", []string{"Symbol", "Quantity"}, []string{"ABC", "3"})
	for name, c := range map[string]struct {
		sheets  []xlsx.Sheet
		read    []string
		omitted []Omitted
		err     error
	}{
		"one":                      {[]xlsx.Sheet{august, sheetOf("Empty")}, []string{" 1"}, nil, nil},
		"two":                      {[]xlsx.Sheet{august, september}, []string{"August 1", "September 2"}, nil, nil},
		"a summary first":          {[]xlsx.Sheet{summary, september}, []string{" 2"}, []Omitted{{OmittedSheet, "Summary", 2}}, nil},
		"a hidden one and shares":  {[]xlsx.Sheet{hidden, holdings, september}, []string{" 2"}, []Omitted{{OmittedSheet, "Old", 2}, {OmittedSheet, "Shares", 2}}, nil},
		"nothing but a summary":    {[]xlsx.Sheet{summary}, []string{" 1"}, nil, nil},
		"nothing but shares":       {[]xlsx.Sheet{holdings}, nil, nil, ErrHoldings},
		"nothing":                  {[]xlsx.Sheet{sheetOf("Empty")}, nil, nil, ErrEmpty},
		"no names for the columns": {[]xlsx.Sheet{sheetOf("A", []string{"2026-09-15", "RENT", "-900.00"}), summary}, []string{" 1"}, []Omitted{{OmittedSheet, "Summary", 2}}, nil},
	} {
		s, err := openBook(xlsx.Book{Sheets: c.sheets})
		if !errors.Is(err, c.err) {
			t.Errorf("%s: %v, want %v", name, err, c.err)
			continue
		} else if err != nil {
			continue
		}
		var read []string
		for _, one := range append([]Source{s}, s.More...) {
			read = append(read, one.Sheet+" "+string(rune('0'+len(one.Lines))))
		}
		if !slices.Equal(read, c.read) || !slices.Equal(s.Omitted, c.omitted) {
			t.Errorf("%s: read %q and left out %+v", name, read, s.Omitted)
		}
	}
}

func TestDaysOfAWorkbookFrom1904(t *testing.T) {
	want := time.Date(2026, 9, 15, 0, 0, 0, 0, time.UTC)
	for text, o := range map[string]dayOptions{
		"46280": {serial: true}, "46280.75": {serial: true}, "44818": {serial: true, from1904: true}, "20260915": {serial: true, from1904: true}, "2026-09-15": {serial: true, from1904: true},
	} {
		if got, err := readDay(text, MonthDay, o); err != nil || !got.Equal(want) {
			t.Errorf("%s: %v, %v", text, got, err)
		}
	}
	if _, err := readDay("46280.75", MonthDay, dayOptions{}); err == nil {
		t.Error("a number is a day in a file that is no spreadsheet")
	}
}

func TestLinesThatAreLeftOutAreCounted(t *testing.T) {
	s, err := OpenText("Statement 06/01/2026 to 06/30/2026\nOpening balance 1,000.00\n06/15/2026 RENT -900.00\nTEA -4.00\n06/16/2026 BUS -1.00\nThank you\n")
	if err != nil || len(s.Lines) != 2 || !slices.Equal(s.Omitted, []Omitted{{OmittedUndated, "Opening balance 1,000.00", 2}}) {
		t.Errorf("got %+v, %v", s, err)
	}
	s, err = OpenTextIn("2026-06-15 RENT ¥90,000\nTEA ¥400\nPage 2\n", "JPY", currency.Units{})
	if err != nil || !slices.Equal(s.Omitted, []Omitted{{OmittedUndated, "TEA ¥400", 1}}) {
		t.Errorf("got %+v, %v", s, err)
	}
	s, err = OpenText("Opening,2026-06-01,500.00\nDate,Description,Amount\n2026-06-15,RENT,-900.00\n")
	if err != nil || len(s.Lines) != 1 || !slices.Equal(s.Omitted, []Omitted{{OmittedAbove, "Opening,2026-06-01,500.00", 1}}) {
		t.Errorf("got %+v, %v", s, err)
	}
}

// The cash of an investment account is an account of its own, and not part of the one before it.
func TestAnInvestmentAccountInAnOFXFile(t *testing.T) {
	const file = "OFXHEADER:100\n<OFX><BANKMSGSRSV1><STMTTRNRS><STMTRS><CURDEF>USD<BANKACCTFROM><ACCTID>111</BANKACCTFROM><BANKTRANLIST>" +
		"<STMTTRN><TRNTYPE>DEBIT<DTPOSTED>20260915<TRNAMT>-900.00<FITID>1<NAME>RENT</STMTTRN></BANKTRANLIST></STMTRS></STMTTRNRS></BANKMSGSRSV1>" +
		"<INVSTMTMSGSRSV1><INVSTMTTRNRS><INVSTMTRS><CURDEF>EUR<INVACCTFROM><BROKERID>b<ACCTID>222</INVACCTFROM><INVTRANLIST>" +
		"<BUYSTOCK><INVBUY><INVTRAN><FITID>x<DTTRADE>20260916</INVTRAN><UNITS>3<TOTAL>-300.00</INVBUY></BUYSTOCK>" +
		"<INVBANKTRAN><STMTTRN><TRNTYPE>CREDIT<DTPOSTED>20260917<TRNAMT>500.00<FITID>2<NAME>DEPOSIT</STMTTRN><SUBACCTFUND>CASH</INVBANKTRAN>" +
		"</INVTRANLIST></INVSTMTRS></INVSTMTTRNRS></INVSTMTMSGSRSV1></OFX>"
	s, err := OpenText(file)
	if err != nil || len(s.Accounts) != 2 || s.CutOff {
		t.Fatalf("got %+v, %v", s, err)
	}
	bank, broker := s.Accounts[0], s.Accounts[1]
	if bank.AccountID != "111" || bank.Currency != "USD" || len(bank.Transactions) != 1 {
		t.Errorf("the bank: %+v", bank)
	}
	if broker.AccountID != "222" || broker.Currency != "EUR" || len(broker.Transactions) != 1 || broker.Transactions[0].Name != "DEPOSIT" {
		t.Errorf("the broker: %+v", broker)
	}
	if !slices.Equal(s.Omitted, []Omitted{{OmittedTrades, "222", 1}}) {
		t.Errorf("left out: %+v", s.Omitted)
	}
}
