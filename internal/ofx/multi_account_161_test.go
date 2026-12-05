// SPDX-License-Identifier: MIT

package ofx

import (
	"strings"
	"testing"
)

func TestParseXMLRejectsMultiAccountOFX161(t *testing.T) {
	multi := `<?OFX OFXHEADER="200"?>
<OFX>
  <BANKMSGSRSV1>
    <STMTTRNRS>
      <STMTRS>
        <BANKACCTFROM><ACCTID>CHK-1001</ACCTID></BANKACCTFROM>
        <BANKTRANLIST>
          <STMTTRN><DTPOSTED>20260701</DTPOSTED><TRNAMT>-20.00</TRNAMT><FITID>f1</FITID><NAME>Coffee</NAME></STMTTRN>
        </BANKTRANLIST>
      </STMTRS>
    </STMTTRNRS>
    <STMTTRNRS>
      <STMTRS>
        <BANKACCTFROM><ACCTID>SAV-2002</ACCTID></BANKACCTFROM>
        <BANKTRANLIST>
          <STMTTRN><DTPOSTED>20260702</DTPOSTED><TRNAMT>-35.00</TRNAMT><FITID>f2</FITID><NAME>Transfer Fee</NAME></STMTTRN>
        </BANKTRANLIST>
      </STMTRS>
    </STMTTRNRS>
  </BANKMSGSRSV1>
</OFX>`
	res, err := ParseDetailed(strings.NewReader(multi), 2)
	if err == nil {
		t.Fatalf("expected multi-account error, got %d rows", len(res.Rows))
	}
	if len(res.Accounts) != 2 || res.Accounts[0] != "CHK-1001" || res.Accounts[1] != "SAV-2002" {
		t.Fatalf("Accounts = %+v, want [CHK-1001 SAV-2002]", res.Accounts)
	}

	single := `<OFX><BANKMSGSRSV1><STMTTRNRS><STMTRS><BANKACCTFROM><ACCTID>CHK-1001</ACCTID></BANKACCTFROM><BANKTRANLIST><STMTTRN><DTPOSTED>20260701</DTPOSTED><TRNAMT>-20.00</TRNAMT><FITID>f1</FITID><NAME>Coffee</NAME></STMTTRN></BANKTRANLIST></STMTRS></STMTTRNRS></BANKMSGSRSV1></OFX>`
	resSingle, err := ParseDetailed(strings.NewReader(single), 2)
	if err != nil || len(resSingle.Rows) != 1 || resSingle.Rows[0].AccountID != "CHK-1001" {
		t.Fatalf("single-account OFX = (%+v, %v)", resSingle, err)
	}
}
