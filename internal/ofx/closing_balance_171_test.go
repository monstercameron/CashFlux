// SPDX-License-Identifier: MIT

package ofx

import (
	"strings"
	"testing"
	"time"
)

func TestParseXMLPreservesStatementWindowAndClosingBalance171(t *testing.T) {
	raw := `<?OFX OFXHEADER="200"?>
<OFX>
  <BANKMSGSRSV1>
    <STMTTRNRS>
      <STMTRS>
        <BANKACCTFROM><ACCTID>CHK-1</ACCTID></BANKACCTFROM>
        <BANKTRANLIST>
          <DTSTART>20261101</DTSTART>
          <DTEND>20261130</DTEND>
          <STMTTRN><DTPOSTED>20261115</DTPOSTED><TRNAMT>-32.00</TRNAMT><FITID>1</FITID><NAME>Lunch</NAME></STMTTRN>
          <STMTTRN><DTPOSTED>20261118</DTPOSTED><TRNAMT>-12.00</TRNAMT><FITID>2</FITID><NAME>Coffee</NAME></STMTTRN>
          <STMTTRN><DTPOSTED>20261119</DTPOSTED><TRNAMT>5.00</TRNAMT><FITID>3</FITID><NAME>Rebate</NAME></STMTTRN>
        </BANKTRANLIST>
        <LEDGERBAL>
          <BALAMT>961.00</BALAMT>
          <DTASOF>20261130</DTASOF>
        </LEDGERBAL>
      </STMTRS>
    </STMTTRNRS>
  </BANKMSGSRSV1>
</OFX>`
	res, err := ParseDetailed(strings.NewReader(raw), 2)
	if err != nil {
		t.Fatalf("ParseDetailed: %v", err)
	}
	wantStart := time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC)
	wantEnd := time.Date(2026, 11, 30, 0, 0, 0, 0, time.UTC)
	if !res.StatementStart.Equal(wantStart) || !res.StatementEnd.Equal(wantEnd) {
		t.Fatalf("window = %v..%v, want %v..%v", res.StatementStart, res.StatementEnd, wantStart, wantEnd)
	}
	if !res.HasClosingBalance || res.ClosingBalanceMinor != 96100 || !res.ClosingBalanceAsOf.Equal(wantEnd) {
		t.Fatalf("closing = has:%v amt:%d asOf:%v, want true/96100/%v", res.HasClosingBalance, res.ClosingBalanceMinor, res.ClosingBalanceAsOf, wantEnd)
	}
}
