// SPDX-License-Identifier: MIT

package importdraft

import (
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/extract"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/staging"
)

func TestParseStatementDraftKeepsUnreadableLinesAndRawText_620(t *testing.T) {
	acct := domain.Account{ID: "chk", Name: "Checking", Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "USD"}
	input := "date,description,amount\n2026-03-01,Coffee,-5.50\n2026-13-45,Rent,-1200.00\n2026-03-03,Bus,notanumber\n"
	res := ParseStatementDraft(input, acct, true, "USD", nil, StatementParseOptions{}, translation)
	if res.Err != nil {
		t.Fatal(res.Err)
	}
	if len(res.Rows) != 3 {
		t.Fatalf("got %d rows, want 3 (unreadable lines must not be dropped)", len(res.Rows))
	}
	if res.InvalidRows != 2 || len(res.Errors) != 2 {
		t.Fatalf("got InvalidRows=%d Errors=%v, want 2", res.InvalidRows, res.Errors)
	}
	if !strings.Contains(res.Rows[1].Description, "Rent") || !strings.Contains(res.Rows[1].Description, "2026-13-45") {
		t.Fatalf("unreadable Rent line lost raw text: %+v", res.Rows[1])
	}
	if !strings.Contains(res.Rows[2].Description, "Bus") || !strings.Contains(res.Rows[2].Description, "notanumber") {
		t.Fatalf("unreadable Bus line lost raw text: %+v", res.Rows[2])
	}
}

func TestParseStatementDraftOFXKeepsBadAmountLine_620(t *testing.T) {
	ofx := `OFXHEADER:100
<OFX><BANKMSGSRSV1><STMTTRNRS><STMTRS><CURDEF>USD<BANKACCTFROM><ACCTID>1234</BANKACCTFROM><BANKTRANLIST>
<STMTTRN><DTPOSTED>20260301<TRNAMT>-10.00<FITID>1<NAME>Good Coffee</STMTTRN>
<STMTTRN><DTPOSTED>20260302<TRNAMT>BAD<FITID>2<NAME>Broken Rent</STMTTRN>
</BANKTRANLIST></STMTRS></STMTTRNRS></BANKMSGSRSV1></OFX>`
	acct := domain.Account{ID: "chk", Name: "Checking", Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "USD"}
	res := ParseStatementDraft(ofx, acct, true, "USD", nil, StatementParseOptions{}, translation)
	if res.Err != nil {
		t.Fatal(res.Err)
	}
	if len(res.Rows) != 2 || res.InvalidRows != 1 {
		t.Fatalf("expected 2 rows with 1 invalid, got rows=%d invalid=%d", len(res.Rows), res.InvalidRows)
	}
	if !strings.Contains(res.Rows[1].Description, "Broken Rent") {
		t.Fatalf("unreadable OFX row lost description: %+v", res.Rows[1])
	}
}

func TestCheckRunningBalancesDetectsGapAndAcceptsClean_620(t *testing.T) {
	acct := domain.Account{ID: "chk", Name: "Checking", Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "USD"}
	clean := ParseStatementDraft("date,description,amount,balance\n2026-03-01,Coffee,-10.00,990.00\n2026-03-02,Groceries,-20.00,970.00\n", acct, true, "USD", nil, StatementParseOptions{}, translation)
	okCheck := CheckRunningBalances(clean.Rows, clean.Balances, false, 2)
	if !okCheck.HasBalances || okCheck.BreakLine != 0 || okCheck.Off != 0 {
		t.Fatalf("clean running balance failed: %+v", okCheck)
	}

	gap := ParseStatementDraft("date,description,amount,balance\n2026-03-01,Coffee,-10.00,990.00\n2026-03-02,Groceries,-20.00,890.00\n", acct, true, "USD", nil, StatementParseOptions{}, translation)
	badCheck := CheckRunningBalances(gap.Rows, gap.Balances, false, 2)
	if !badCheck.HasBalances || badCheck.BreakLine != 2 || badCheck.Off != 8000 {
		t.Fatalf("expected break at line 2 with off=8000, got %+v", badCheck)
	}
}

func TestParseStatementDraftCardSignQuestionAndFlip_618(t *testing.T) {
	card := domain.Account{ID: "cc", Name: "Card", Class: domain.ClassLiability, Type: domain.TypeCreditCard, Currency: "USD"}
	input := "date,description,amount\n2026-03-01,Market,45.99\n2026-03-02,Cafe,12.50\n"
	res := ParseStatementDraft(input, card, true, "USD", nil, StatementParseOptions{}, translation)
	if res.SignExample != "45.99" {
		t.Fatalf("expected SignExample=45.99, got %q", res.SignExample)
	}
	flipped := ParseStatementDraft(input, card, true, "USD", nil, StatementParseOptions{SignChoice: "plus", TurnSigns: true}, translation)
	if flipped.SignExample != "" || flipped.Rows[0].Amount != "-45.99" || flipped.Rows[1].Amount != "-12.50" {
		t.Fatalf("flipped rows unexpected: %+v", flipped)
	}
}

func TestApprovedSpendRowsExcludesDuplicatesAndMatchesLiabilitySign_618(t *testing.T) {
	day := time.Date(2026, 3, 1, 0, 0, 0, 0, time.UTC)
	batch := staging.Batch{Rows: []staging.Row{
		{ID: "dup", Verdict: staging.Duplicate, Date: day, AmountMinor: -20000, InflowSign: 1, Currency: "USD"},
		{ID: "new", Verdict: staging.New, Date: day, AmountMinor: 30000, InflowSign: -1, Currency: "USD"},
	}}
	rows := ApprovedSpendRows(batch, "USD", nil)
	if len(rows) != 1 || rows[0].ID != "new" || rows[0].Amount != "-300.00" {
		t.Fatalf("unexpected ApprovedSpendRows: %+v", rows)
	}
	// MonthlySpend on ApprovedSpendRows reports exactly $300 out (never $500).
	spend := MonthlySpend(rows, "USD", nil)
	if spend.Err != nil || len(spend.Months) != 1 || spend.Months[0].Out != 30000 {
		t.Fatalf("unexpected MonthlySpend: %+v", spend)
	}
	_ = money.Zero("USD")
	_ = extract.Row{}
}

func TestRunningBalanceNoticeAndAccountHelpers(t *testing.T) {
	acct := domain.Account{ID: "chk", Name: "Checking", Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "USD"}
	parsed := ParseStatementDraftForAccount("date,description,amount,balance\n2026-03-01,Coffee,-10.00,990.00\n2026-03-02,Groceries,-20.00,890.00\n", []domain.Account{acct}, "chk", "USD", nil, StatementParseOptions{}, translation)
	msg, warn, show := RunningBalanceNotice(parsed.Rows, parsed.Balances, []domain.Account{acct}, "chk", "USD", nil, translation, func(m money.Money) string { return m.String() })
	if !show || !warn || msg == "" {
		t.Fatalf("expected warning notice, got msg=%q warn=%v show=%v", msg, warn, show)
	}
	okParsed := ParseStatementDraftForAccount("date,description,amount,balance\n2026-03-01,Coffee,-10.00,990.00\n2026-03-02,Groceries,-20.00,970.00\n", []domain.Account{acct}, "chk", "USD", nil, StatementParseOptions{}, translation)
	msg, warn, show = RunningBalanceNotice(okParsed.Rows, okParsed.Balances, []domain.Account{acct}, "chk", "USD", nil, translation, func(m money.Money) string { return m.String() })
	if !show || warn || msg == "" {
		t.Fatalf("expected ok notice, got msg=%q warn=%v show=%v", msg, warn, show)
	}
	card := domain.Account{ID: "cc", Name: "Card", Class: domain.ClassLiability, Type: domain.TypeCreditCard, Currency: "USD"}
	batch := staging.Batch{Rows: []staging.Row{
		{ID: "p1", Verdict: staging.New, RawDescription: "Market", AmountMinor: 4599, InflowSign: -1, Currency: "USD"},
	}}
	_, signEx := PreflightSummary(batch, []domain.Account{card}, nil, "cc", nil, false)
	if signEx != "45.99" {
		t.Fatalf("expected signEx=45.99, got %q", signEx)
	}
	_, signEx = PreflightSummary(batch, []domain.Account{card}, nil, "cc", nil, true)
	if signEx != "" {
		t.Fatalf("expected empty signEx when already flipped, got %q", signEx)
	}
}
