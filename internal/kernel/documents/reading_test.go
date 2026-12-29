// SPDX-License-Identifier: MIT

package documents

import (
	"context"
	"errors"
	"fmt"
	"math"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/statement"
)

func question(t *testing.T, r Review, kind QuestionKind) Question {
	t.Helper()
	at := slices.IndexFunc(r.Questions, func(q Question) bool { return q.Kind == kind })
	if at < 0 {
		t.Fatalf("there is no question %q in %+v", kind, r.Questions)
	}
	return r.Questions[at]
}

func TestWhatTheFileLeavesOpenIsAskedOnce(t *testing.T) {
	h := newHome(t)
	r := h.receipt("first", "Date,Description,Amount\n03/04/2026,SHOP,-5.00\n", File{Name: "first.csv"})
	if q := question(t, r, QuestionAccount); !q.Open || len(q.Options) != 3 || r.Sums.Before != nil {
		t.Errorf("got %+v, %+v", q, r.Sums)
	}
	q := question(t, r, QuestionOrder)
	if !q.Open || q.Example != "03/04/2026" || len(q.Options) != 2 || q.Options[0].ID != "2026-03-04" || q.Options[1].ID != "2026-04-03" {
		t.Fatalf("got %+v", q)
	}
	_, err := h.s.Add(t.Context(), "first", r.Stamp)
	refused(t, err, ProblemOpen)
	_, err = h.s.Answer(t.Context(), "first", QuestionOrder, "2026-05-05")
	refused(t, err, ProblemChoice)
	_, err = h.s.Answer(t.Context(), "first", "color", "red")
	refused(t, err, ProblemChoice)
	h.ok(h.s.Answer(t.Context(), "first", QuestionAccount, "checking"))
	h.ok(h.s.Answer(t.Context(), "first", QuestionOrder, "2026-04-03"))
	if r = h.review("first"); !r.Lines.New[0].Day.Equal(on(time.April, 3)) || question(t, r, QuestionOrder).Chosen != "2026-04-03" {
		t.Errorf("got %+v", r.Lines.New)
	}
	h.add("first")
	// The next file of the account is read the same way.
	if r = h.read("second", "checking", "05/04/2026,SHOP,-6.00\n"); question(t, r, QuestionOrder).Open || !r.Lines.New[0].Day.Equal(on(time.April, 5)) {
		t.Errorf("got %+v", r)
	}
}

// The headings of a printed statement are not kept, so what they say about its days has to be.
func TestAPrintedStatementWithTheDayFirst(t *testing.T) {
	h := newHome(t)
	const file = "Statement period 01/05/2026 - 31/05/2026\n05/05 GROCER -45.00\n06/05 RENT -900.00\n"
	if r := h.receipt("may", file, File{Name: "may.txt", AccountID: "checking"}); r.Counts.New != 2 || slices.ContainsFunc(r.Questions, func(q Question) bool { return q.Open }) {
		t.Fatalf("got %+v", r)
	}
	h.add("may")
	h.want("checking 05-05 GROCER -45.00", "checking 05-06 RENT -900.00")
	if x := kerneltest.All(t, h.Fixture, kernel.Transactions)[0]; x.Date.Year() != 2026 {
		t.Errorf("booked on %v", x.Date)
	}
}

// The balances say which way each line went, but not of the oldest one. A person is asked about that line alone.
func TestTheOldestLineWithoutASignIsAsked(t *testing.T) {
	const paid = "Date,Description,Amount,Balance\n2026-06-04,BUS,20.00,1135.00\n2026-06-03,RENT,900.00,1155.00\n2026-06-02,GROCER,45.00,2055.00\n2026-06-01,ACME,2000.00,2100.00\n"
	h := newHome(t)
	r := h.receipt("june", paid, File{Name: "june.csv", AccountID: "checking"})
	if len(r.Lines.Need) != 1 || len(r.Lines.New) != 3 || slices.ContainsFunc(r.Questions, func(q Question) bool { return q.Open }) {
		t.Fatalf("got %+v", r)
	}
	line := r.Lines.Need[0]
	if line.Text != "ACME" || line.Problem != UnreadableDirection || line.Amount != nil || line.Likely == nil || line.Likely.Amount != -2000_00 {
		t.Errorf("got %+v", line)
	}
	_, err := h.s.Add(t.Context(), "june", r.Stamp)
	refused(t, err, ProblemOpen)
	_, err = h.s.Decide(t.Context(), "june", Decision{Kind: CameIn}, r.Lines.New[0].ID)
	refused(t, err, ProblemDecision)

	h.ok(h.s.Decide(t.Context(), "june", Decision{Kind: WentOut}, line.ID))
	h.ok(h.s.Decide(t.Context(), "june", Decision{Kind: Again}, line.ID))
	if r = h.review("june"); len(r.Lines.Need) != 1 {
		t.Fatalf("the answer was not taken back: %+v", r.Lines)
	}
	h.ok(h.s.Decide(t.Context(), "june", Decision{Kind: CameIn}, line.ID))
	if r = h.review("june"); len(r.Lines.Need) != 0 || r.Sums.In.Amount != 2000_00 || r.Sums.Out.Amount != 965_00 {
		t.Fatalf("got %+v", r.Sums)
	}
	h.add("june")
	h.want("checking 06-01 ACME 2000.00", "checking 06-02 GROCER -45.00", "checking 06-03 RENT -900.00", "checking 06-04 BUS -20.00")

	// The next file overlaps. Whoever says the same about the line again finds the payment that is there.
	r = h.receipt("again", paid+"2026-05-31,SHOP,5.00,100.00\n", File{Name: "again.csv", AccountID: "checking"})
	if len(r.Lines.Here) != 4 || len(r.Lines.Need) != 1 || r.Lines.Need[0].Text != "SHOP" {
		t.Errorf("got %+v", r.Lines)
	}
}

func TestPurchasesWithAPlus(t *testing.T) {
	h := newHome(t)
	r := h.read("card", "card", "06/13/2026,SHOP,45.99\n06/14/2026,CAFE,3.00\n06/20/2026,PAYMENT THANK YOU,-20.00\n")
	if q := question(t, r, QuestionSign); !q.Open {
		t.Fatalf("got %+v", q)
	}
	h.ok(h.s.Answer(t.Context(), "card", QuestionSign, SignPlus))
	r = h.review("card")
	if r.Sums.Out.Amount != 48_99 || r.Sums.In.Amount != 20_00 || !r.Sums.Owed || r.Sums.After.Amount != 28_99 {
		t.Errorf("got %+v", r.Sums)
	}
	h.add("card")
	h.want("card 06-13 SHOP -45.99", "card 06-14 CAFE -3.00", "card 06-20 PAYMENT THANK YOU 20.00")
	for _, x := range kerneltest.All(t, h.Fixture, kernel.Transactions) {
		if paid := x.Amount.Amount > 0; x.ExcludeFromReports != paid || slices.Contains(x.Tags, cardPayment) != paid {
			t.Errorf("a payment on the card is no income: %+v", x)
		}
	}
}

// A card file whose purchases are positive and whose refunds are negative has no repayment line, yet
// most lines go the wrong way; the same holds for a card OFX file (#618).
func TestCardFilesWithPositivePurchasesAskTheSign(t *testing.T) {
	t.Run("csv with a negative refund", func(t *testing.T) {
		h := newHome(t)
		r := h.read("card", "card", "06/13/2026,GROCERY,45.99\n06/14/2026,CAFE,12.50\n06/15/2026,GAS,38.00\n06/16/2026,TARGET RETURN,-5.00\n")
		if q := question(t, r, QuestionSign); !q.Open {
			t.Fatalf("expected open sign question, got %+v", q)
		}
		h.ok(h.s.Answer(t.Context(), "card", QuestionSign, SignPlus))
		r = h.review("card")
		if r.Sums.Out.Amount != 96_49 || r.Sums.In.Amount != 5_00 {
			t.Errorf("got %+v", r.Sums)
		}
		h.add("card")
		h.want("card 06-13 GROCERY -45.99", "card 06-14 CAFE -12.50", "card 06-15 GAS -38.00", "card 06-16 TARGET RETURN 5.00")
	})

	t.Run("ofx card with positive purchases", func(t *testing.T) {
		h := newHome(t)
		file := ofxHead + "<CREDITCARDMSGSRSV1><CCSTMTTRNRS><CCSTMTRS><CURDEF>USD<CCACCTFROM><ACCTID>9876</CCACCTFROM>" +
			"<BANKTRANLIST><DTSTART>20260601<DTEND>20260630" +
			ofxLine("1", "20260613", "45.99", "GROCERY") +
			ofxLine("2", "20260614", "12.50", "CAFE") +
			ofxLine("3", "20260620", "-20.00", "PAYMENT THANK YOU") +
			"</BANKTRANLIST><LEDGERBAL><BALAMT>-38.49<DTASOF>20260630</LEDGERBAL></CCSTMTRS></CCSTMTTRNRS></CREDITCARDMSGSRSV1></OFX>"
		if _, err := h.s.Read(t.Context(), "ccofx", File{Name: "card.ofx", Data: []byte(file), AccountID: "card"}); err != nil {
			t.Fatal(err)
		}
		r := h.review("ccofx")
		if q := question(t, r, QuestionSign); !q.Open {
			t.Fatalf("expected open sign question for card OFX, got %+v", q)
		}
		h.ok(h.s.Answer(t.Context(), "ccofx", QuestionSign, SignPlus))
		h.add("ccofx")
		h.want("card 06-13 GROCERY -45.99", "card 06-14 CAFE -12.50", "card 06-20 PAYMENT THANK YOU 20.00")
	})

	t.Run("review totals count only new lines", func(t *testing.T) {
		h := newHome(t)
		h.read("first", "checking", "06/15/2026,RENT,-200.00\n")
		h.add("first")
		r := h.read("second", "checking", "06/15/2026,RENT,-200.00\n06/16/2026,GROCERY,-300.00\n")
		if r.Counts != (Counts{Lines: 2, New: 1, Here: 1}) || r.Sums.Out.Amount != 300_00 || r.Sums.In.Amount != 0 {
			t.Errorf("got counts %+v, sums %+v", r.Counts, r.Sums)
		}
	})
}

// A card that is kept with what is owed above zero books the same file with the other sign.
func TestACardWithDebtAboveZero(t *testing.T) {
	h := newHome(t)
	visa := account("visa", "Visa", domain.TypeCreditCard, 0)
	visa.LiabilitySign = domain.LiabilityPositiveOwed
	kerneltest.Seed(t, h.Fixture, kernel.Accounts, visa)
	r := h.read("visa", "visa", "06/13/2026,SHOP,-45.99\n06/20/2026,PAYMENT THANK YOU,20.00\n")
	if r.Lines.New[0].Amount.Amount != -45_99 || !r.Sums.Owed || !r.Sums.Debt || r.Sums.After.Amount != 25_99 {
		t.Errorf("got %+v", r.Sums)
	}
	h.add("visa")
	h.want("visa 06-13 SHOP 45.99", "visa 06-20 PAYMENT THANK YOU -20.00")
	if r = h.read("again", "visa", "06/13/2026,SHOP,-45.99\n"); r.Counts.Here != 1 {
		t.Errorf("got %+v", r.Counts)
	}
	// A receipt finds its payment there too.
	if r = h.receipt("till", "SHOP\n06/13/2026\nLamp 45.99\nTotal 45.99", File{}); len(r.Lines.Need[0].Others) != 1 || r.Lines.Need[0].Others[0].Amount.Amount != -45_99 {
		t.Errorf("got %+v", r.Lines.Need)
	}
	h.ok(h.s.Categorize(t.Context(), "till", "food", "1.1"))
	h.decide("till", Decision{Kind: Same}, "1")
	h.add("till")
}

func TestDebtSumsCrossingZero(t *testing.T) {
	t.Run("negative owed crosses to favor", func(t *testing.T) {
		h := newHome(t)
		visa := account("visa", "Visa", domain.TypeCreditCard, -200_00)
		visa.LiabilitySign = domain.LiabilityNegativeOwed
		kerneltest.Seed(t, h.Fixture, kernel.Accounts, visa)
		r := h.read("pay", "visa", "06/20/2026,PAYMENT THANK YOU,500.00\n")
		if !r.Sums.Debt || r.Sums.Owed || r.Sums.DebtMove() != MoveToFavor || r.Sums.Before.Amount != -200_00 || r.Sums.After.Amount != 300_00 {
			t.Errorf("got %+v move=%q", r.Sums, r.Sums.DebtMove())
		}
	})
	t.Run("positive owed crosses to favor", func(t *testing.T) {
		h := newHome(t)
		visa := account("visa", "Visa", domain.TypeCreditCard, 200_00)
		visa.LiabilitySign = domain.LiabilityPositiveOwed
		kerneltest.Seed(t, h.Fixture, kernel.Accounts, visa)
		r := h.read("pay", "visa", "06/20/2026,PAYMENT THANK YOU,500.00\n")
		if !r.Sums.Debt || r.Sums.Owed || r.Sums.DebtMove() != MoveToFavor || r.Sums.Before.Amount != -200_00 || r.Sums.After.Amount != 300_00 {
			t.Errorf("got %+v move=%q", r.Sums, r.Sums.DebtMove())
		}
	})
	t.Run("favor crosses to owed", func(t *testing.T) {
		h := newHome(t)
		visa := account("visa", "Visa", domain.TypeCreditCard, 300_00)
		visa.LiabilitySign = domain.LiabilityNegativeOwed
		kerneltest.Seed(t, h.Fixture, kernel.Accounts, visa)
		r := h.read("buy", "visa", "06/20/2026,SHOP,-500.00\n")
		if !r.Sums.Debt || r.Sums.Owed || r.Sums.DebtMove() != MoveToOwed || r.Sums.Before.Amount != 300_00 || r.Sums.After.Amount != -200_00 {
			t.Errorf("got %+v move=%q", r.Sums, r.Sums.DebtMove())
		}
	})
}

func TestColumnsThatAreNotRecognized(t *testing.T) {
	h := newHome(t)
	r := h.receipt("odd", "When,Who,Plus,Minus,Note\n06/13/2026,SHOP,,5.00,x\n06/14/2026,PAY,7.00,,y\n", File{Name: "odd.csv", AccountID: "checking"})
	if !r.ColumnsOpen || len(r.Columns) != 5 || r.Columns[1].Name != "Who" {
		t.Fatalf("got %v, %+v", r.ColumnsOpen, r.Columns)
	}
	_, err := h.s.Add(t.Context(), "odd", r.Stamp)
	refused(t, err, ProblemOpen)
	for _, bad := range []map[Column]int{
		{ColumnDay: 0, ColumnText: 1}, {ColumnDay: 0, ColumnAmount: 2}, {ColumnDay: 0, ColumnText: 1, ColumnAmount: 1}, {ColumnDay: 0, ColumnText: 1, ColumnAmount: 9},
		{ColumnDay: 0, ColumnText: 1, "size": 2}, {ColumnDay: 0, ColumnText: 1, ColumnAmount: 2, ColumnIn: 3},
	} {
		_, err := h.s.SetColumns(t.Context(), "odd", bad)
		refused(t, err, ProblemColumns)
	}
	h.ok(h.s.SetColumns(t.Context(), "odd", map[Column]int{ColumnDay: 0, ColumnText: 1, ColumnIn: 2, ColumnOut: 3}))
	r = h.review("odd")
	if r.ColumnsOpen || r.Columns[3].Is != ColumnOut || r.Sums.In.Amount != 7_00 || r.Sums.Out.Amount != 5_00 {
		t.Errorf("got %+v, %+v", r.Columns, r.Sums)
	}
	h.add("odd")
	if r = h.receipt("odd2", "When,Who,Plus,Minus,Note\n06/15/2026,SHOP,,6.00,x\n", File{Name: "odd2.csv", AccountID: "checking"}); r.ColumnsOpen || r.Counts.New != 1 {
		t.Errorf("the columns are remembered: %+v", r.Columns)
	}
}

const ofxHead = "OFXHEADER:100\n\n<OFX><SIGNONMSGSRSV1></SIGNONMSGSRSV1><BANKMSGSRSV1>"

func bankFile(accounts ...string) string {
	return ofxHead + strings.Join(accounts, "") + "</BANKMSGSRSV1></OFX>"
}

func ofxAccount(number, balance string, lines ...string) string {
	return "<STMTTRNRS><STMTRS><CURDEF>USD<BANKACCTFROM><BANKID>1<ACCTID>" + number + "<ACCTTYPE>CHECKING</BANKACCTFROM><BANKTRANLIST><DTSTART>20260601<DTEND>20260630" +
		strings.Join(lines, "") + "</BANKTRANLIST><LEDGERBAL><BALAMT>" + balance + "<DTASOF>20260630</LEDGERBAL></STMTRS></STMTTRNRS>"
}

func ofxLine(id, day, amount, name string) string {
	return "<STMTTRN><TRNTYPE>DEBIT<DTPOSTED>" + day + "<TRNAMT>" + amount + "<FITID>" + id + "<NAME>" + name + "</STMTTRN>"
}

func TestABankFileWithTwoAccounts(t *testing.T) {
	h := newHome(t)
	kerneltest.Seed(t, h.Fixture, kernel.Accounts, func() domain.Account {
		a := account("joint", "Joint", domain.TypeChecking, 0)
		a.Mask = "4321"
		return a
	}())
	file := bankFile(ofxAccount("0004321", "-5.00", ofxLine("a", "20260613", "-5.00", "SHOP")), ofxAccount("999", "7.00", ofxLine("b", "20260614", "7.00", "PAY")))
	for _, id := range []string{"bank", "same file"} {
		out, err := h.s.Read(t.Context(), id, File{Name: "bank.ofx", Data: []byte(file), AccountID: "checking"})
		if err != nil || out.ImportID != "bank" || out.Others != 1 {
			t.Fatalf("got %+v, %v", out, err)
		}
	}
	first, second := h.review("bank"), h.review("bank-2")
	if first.AccountID != "joint" || !question(t, second, QuestionAccount).Open || first.Check.End.Amount != -5_00 || !first.To.Equal(on(time.June, 30)) {
		t.Fatalf("got %+v, %+v", first, second.Questions)
	}
	if rows := h.page(View{}).Open; len(rows) != 2 || first.Part != "4321" || second.Part != "999" || rows[0].Part == rows[1].Part {
		t.Errorf("the rows do not say which account of the bank they are for: %+v", rows)
	}
	h.ok(h.s.Answer(t.Context(), "bank-2", QuestionAccount, "savings"))
	h.add("bank")
	h.add("bank-2")
	h.want("joint 06-13 SHOP -5.00", "savings 06-14 PAY 7.00")
	// The bank's own number tells two equal payments apart, and the account is known now.
	file = bankFile(ofxAccount("999", "14.00", ofxLine("b", "20260614", "7.00", "PAY"), ofxLine("c", "20260614", "7.00", "PAY")))
	if _, err := h.s.Read(t.Context(), "next", File{Name: "next.ofx", Data: []byte(file)}); err != nil {
		t.Fatal(err)
	}
	if r := h.review("next"); r.AccountID != "savings" || r.Counts != (Counts{Lines: 2, New: 1, Here: 1}) {
		t.Errorf("got %+v, %+v", r.AccountID, r.Lines)
	}
}

// An OFX file without CURDEF reads its closing balance in the account's currency (not always 2
// decimals), and one bad TRNAMT only marks that line unreadable instead of refusing the file (#620).
func TestOFXClosingBalanceCurrencyAndBadAmount(t *testing.T) {
	t.Run("closing balance without CURDEF uses account decimals", func(t *testing.T) {
		h := newHome(t)
		jpy := account("yen", "Yen", domain.TypeChecking, 0)
		jpy.Currency, jpy.OpeningBalance.Currency = "JPY", "JPY"
		kerneltest.Seed(t, h.Fixture, kernel.Accounts, jpy)

		jpyOFX := ofxHead + "<STMTTRNRS><STMTRS><BANKACCTFROM><BANKID>1<ACCTID>7777<ACCTTYPE>CHECKING</BANKACCTFROM>" +
			"<BANKTRANLIST><DTSTART>20260601<DTEND>20260630" +
			ofxLine("j1", "20260613", "-5000", "RAMEN") +
			"</BANKTRANLIST><LEDGERBAL><BALAMT>45000<DTASOF>20260630</LEDGERBAL></STMTRS></STMTTRNRS></BANKMSGSRSV1></OFX>"
		if _, err := h.s.Read(t.Context(), "jpyofx", File{Name: "yen.ofx", Data: []byte(jpyOFX)}); err != nil {
			t.Fatal(err)
		}
		h.ok(h.s.Answer(t.Context(), "jpyofx", QuestionAccount, "yen"))
		r := h.review("jpyofx")
		if r.Check == nil || r.Check.End == nil || r.Check.End.Amount != 45000 || r.Check.End.Currency != "JPY" {
			t.Fatalf("JPY closing balance got %+v, want JPY 45000", r.Check)
		}
		if r.Lines.New[0].Amount == nil || r.Lines.New[0].Amount.Amount != -5000 {
			t.Errorf("JPY line got %+v", r.Lines.New)
		}
		// Replacing the closing balance explicitly overrides EndRaw.
		manual := money.New(40000, "JPY")
		h.ok(h.s.SetStatement(t.Context(), "jpyofx", nil, &manual))
		if r = h.review("jpyofx"); r.Check == nil || r.Check.End == nil || r.Check.End.Amount != 40000 {
			t.Errorf("after SetStatement got %+v", r.Check)
		}
	})

	t.Run("one bad amount in OFX keeps the rest and flags only the bad line", func(t *testing.T) {
		h := newHome(t)
		file := bankFile(ofxAccount("999", "0.00",
			ofxLine("ok1", "20260613", "-5.00", "COFFEE"),
			ofxLine("bad", "20260614", "about 9", "TAXI"),
			ofxLine("ok2", "20260615", "-12.00", "LUNCH"),
		))
		if _, err := h.s.Read(t.Context(), "ofxbad", File{Name: "bad.ofx", Data: []byte(file), AccountID: "checking"}); err != nil {
			t.Fatal(err)
		}
		r := h.review("ofxbad")
		if r.Counts != (Counts{Lines: 3, New: 2, Need: 1}) || r.Lines.Need[0].Doubt != DoubtUnreadable || r.Lines.Need[0].Problem != UnreadableAmount || !strings.Contains(r.Lines.Need[0].Raw, "about 9") {
			t.Fatalf("got counts %+v, need %+v", r.Counts, r.Lines.Need)
		}
		_, err := h.s.Add(t.Context(), "ofxbad", r.Stamp)
		refused(t, err, ProblemOpen)
		h.decide("ofxbad", Decision{Kind: Leave}, r.Lines.Need[0].ID)
		h.add("ofxbad")
		h.want("checking 06-13 COFFEE -5.00", "checking 06-15 LUNCH -12.00")
		if d := h.details("ofxbad"); len(d.Lines.Left) != 1 {
			t.Errorf("left-out line missing from history: %+v", d.Lines)
		}
	})
}

// What is kept goes into exports, so of a number of an account only the last four digits are.
func TestTheNumberOfAnAccountIsNotKept(t *testing.T) {
	h := newHome(t)
	read := func(id string, numbers ...string) {
		t.Helper()
		var accounts []string
		for _, number := range numbers {
			accounts = append(accounts, ofxAccount(number, "0.00", ofxLine(id, "20260613", "-5.00", "SHOP")))
		}
		if _, err := h.s.Read(t.Context(), id, File{Name: id + ".ofx", Data: []byte(bankFile(accounts...))}); err != nil {
			t.Fatal(err)
		}
	}
	read("first", "8837714321")
	h.ok(h.s.Answer(t.Context(), "first", QuestionAccount, "savings"))
	h.add("first")
	table := "Account Number,Date,Description,Amount\n8837714321,06/15/2026,CAFE,-3.00\n"
	if _, err := h.s.Read(t.Context(), "table", File{Name: "table.csv", Data: []byte(table)}); err != nil {
		t.Fatal(err)
	}
	if r := h.review("table"); r.AccountID != "savings" || r.Counts.New != 1 {
		t.Errorf("got %+v", r)
	}
	if read("second", "8837714321"); h.review("second").AccountID != "savings" {
		t.Error("the account is not known again")
	}
	for name, value := range h.Store.Dump()["appkv"] {
		if strings.Contains(name+value, "883771") {
			t.Errorf("the number is kept in %s: %s", name, value)
		}
	}
	// Two that end alike cannot be told apart, in one file or among the accounts of the household.
	read("twins", "1114321", "2224321")
	if h.review("twins").AccountID != "" || h.review("twins-2").AccountID != "" {
		t.Error("guessed the account of one of two that end alike")
	}
	for _, id := range []string{"a", "b"} {
		a := account(id, id, domain.TypeChecking, 0)
		a.Mask = "4321"
		kerneltest.Seed(t, h.Fixture, kernel.Accounts, a)
	}
	if read("third", "8837714321"); h.review("third").AccountID != "" {
		t.Error("guessed one of two accounts")
	}
	for from, want := range map[string]string{"4111 1111 1111 1234": "1234", "Joint 00-1234567": "joint - 4567", " My  Card 12 ": "my card 12", "": ""} {
		if got := called(from); got != want {
			t.Errorf("%q: got %q, want %q", from, got, want)
		}
	}
}

func TestFilesThatCannotBeImported(t *testing.T) {
	h := newHome(t)
	for name, tc := range map[string]struct {
		data []byte
		code string
	}{
		"nothing":  {nil, ProblemEmpty},
		"locked":   {[]byte{0xD0, 0xCF, 0x11, 0xE0, 1}, ProblemLocked},
		"holdings": {[]byte("Symbol,Quantity,Price,Market Value\nVTI,3,100.00,300.00\n"), ProblemHoldings},
		"backup":   {[]byte(`{"accounts":[],"transactions":[]}`), ProblemBackup},
		"numbers":  {[]byte{0, 1, 2, 3}, ProblemKind},
		"damaged":  {[]byte("%PDF-1.7 and then nothing"), ProblemDamaged},
		"large":    {make([]byte, 10_000_001), ProblemSize},
		"long":     {[]byte("Date,Description,Amount\n" + strings.Repeat("06/13/2026,SHOP,-1.00\n", 5001)), ProblemLines},
	} {
		_, err := h.s.Read(t.Context(), "file", File{Name: name, Data: tc.data})
		refused(t, err, tc.code)
	}
	if len(kerneltest.All(t, h.Fixture, kernel.Documents)) != 0 {
		t.Error("something was saved")
	}
	for _, file := range []File{{FileID: "gone"}, {AccountID: "gone", Data: []byte("Date,Description,Amount\n" + june)}} {
		if _, err := h.s.Read(t.Context(), "file", file); !errors.Is(err, kernel.ErrNotFound) {
			t.Errorf("got %v", err)
		}
	}
}

func TestFiftyThousandRowCSVHasNoSilentDropsAndIsRefusedWithoutSaving(t *testing.T) {
	const rows = 50_000
	var b strings.Builder
	b.Grow(rows * 28)
	b.WriteString("Date,Description,Amount\n")
	for i := range rows {
		fmt.Fprintf(&b, "06/%02d/2026,SHOP %d,-1.00\n", (i%28)+1, i)
	}
	data := []byte(b.String())

	// Parser layer: every single row must be present with zero silent truncation.
	src, err := statement.OpenIn(data, "USD", nil)
	if err != nil {
		t.Fatalf("statement.OpenIn(50k): %v", err)
	}
	if len(src.Lines) != rows {
		t.Fatalf("statement.OpenIn(50k) got %d lines, want %d", len(src.Lines), rows)
	}
	if src.Lines[0].Number != 2 || src.Lines[rows-1].Number != rows+1 {
		t.Fatalf("unexpected line numbers: first=%d last=%d", src.Lines[0].Number, src.Lines[rows-1].Number)
	}

	// Documents layer: refused cleanly with ProblemLines and zero records saved.
	h := newHome(t)
	_, err = h.s.Read(t.Context(), "csv50k", File{Name: "big.csv", MIME: "text/csv", Data: data, AccountID: "checking", Keep: true})
	refused(t, err, ProblemLines)
	if got := len(kerneltest.All(t, h.Fixture, kernel.Documents)); got != 0 {
		t.Fatalf("documents saved = %d, want 0", got)
	}
	if got := len(kerneltest.All(t, h.Fixture, kernel.Artifacts)); got != 0 {
		t.Fatalf("artifacts saved = %d, want 0", got)
	}
}

func TestCancelledReadLeavesNoHalfSavedData(t *testing.T) {
	h := newHome(t)
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	data := []byte("Date,Description,Amount\n" + june)
	_, err := h.s.Read(ctx, "cancelled", File{Name: "june.csv", MIME: "text/csv", Data: data, AccountID: "checking", Keep: true})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("got err=%v, want context.Canceled", err)
	}
	if got := len(kerneltest.All(t, h.Fixture, kernel.Documents)); got != 0 {
		t.Fatalf("documents saved = %d, want 0", got)
	}
	if got := len(kerneltest.All(t, h.Fixture, kernel.Artifacts)); got != 0 {
		t.Fatalf("artifacts saved = %d, want 0", got)
	}
}

func TestACopyInFiles(t *testing.T) {
	h := newHome(t)
	data := []byte("Date,Description,Amount\n" + june)
	if _, err := h.s.Read(t.Context(), "june", File{Name: "june.csv", MIME: "text/csv", Data: data, AccountID: "checking", Keep: true}); err != nil {
		t.Fatal(err)
	}
	h.add("june")
	kept := h.details("june").FileID
	files := kerneltest.All(t, h.Fixture, kernel.Artifacts)
	if len(files) != 1 || files[0].ID != kept || string(files[0].Bytes) != string(data) {
		t.Fatalf("got %+v", files)
	}
	out, err := h.s.Read(t.Context(), "again", File{FileID: kept})
	if err != nil || out.ImportID != "june" || !out.Finished {
		t.Errorf("got %+v, %v", out, err)
	}
	h.ok(h.s.TakeBack(t.Context(), "june", ChangedAsk))
	if len(kerneltest.All(t, h.Fixture, kernel.Artifacts)) != 1 {
		t.Error("the copy belongs to the person")
	}
}

func TestALineOfAnotherCurrency(t *testing.T) {
	h := newHome(t)
	r := h.receipt("mixed", "Date,Description,Amount,Currency\n06/13/2026,SHOP,-5.00,EUR\n06/14/2026,SHOP,-6.00,USD\n", File{Name: "mixed.csv", AccountID: "checking"})
	if r.Counts != (Counts{Lines: 2, New: 1, Need: 1}) || r.Lines.Need[0].Problem != UnreadableCurrency || r.Lines.Need[0].Currency != "EUR" {
		t.Errorf("got %+v", r.Lines)
	}
}

func TestEditingALine(t *testing.T) {
	h := newHome(t)
	h.read("june", "checking", june)
	h.ok(h.s.EditLine(t.Context(), "june", LineEdit{ID: "new", Day: on(time.June, 29), Text: "Fee", Amount: usd(-1_00)}))
	h.ok(h.s.EditLine(t.Context(), "june", LineEdit{ID: "2", Day: on(time.June, 15), Text: "Rent", Amount: usd(-901_00), FromAccountID: "savings"}))
	r := h.review("june")
	if r.Counts.Lines != 5 || r.Lines.New[0].Raw != "06/15/2026,RENT,-900.00" || r.Lines.New[0].FromAccountID != "savings" || r.Lines.New[4].Number != 0 {
		t.Errorf("got %+v", r.Lines.New)
	}
	euro := money.New(5, "EUR")
	smallest := money.New(math.MinInt64, "USD")
	for code, edit := range map[string]LineEdit{
		ProblemDay:      {ID: "2", Text: "x", Amount: usd(1)},
		ProblemText:     {ID: "2", Day: on(time.June, 1), Amount: usd(1)},
		ProblemAmount:   {ID: "2", Day: on(time.June, 1), Text: "x", Amount: &smallest},
		ProblemCurrency: {ID: "2", Day: on(time.June, 1), Text: "x", Amount: &euro},
		ProblemCategory: {ID: "2", Day: on(time.June, 1), Text: "x", Amount: usd(1), CategoryID: "none"},
		ProblemFrom:     {ID: "2", Day: on(time.June, 1), Text: "x", Amount: usd(1), FromAccountID: "checking"},
	} {
		_, err := h.s.EditLine(t.Context(), "june", edit)
		refused(t, err, code)
	}
	_, err := h.s.Categorize(t.Context(), "june", "none", "2")
	refused(t, err, ProblemCategory)
	for _, err := range []error{
		func() error { _, err := h.s.Categorize(t.Context(), "june", "food", "none"); return err }(),
		func() error { _, err := h.s.Decide(t.Context(), "june", Decision{Kind: Leave}, "none"); return err }(),
		func() error {
			_, err := h.s.EditLine(t.Context(), "june", LineEdit{Day: on(time.June, 1), Text: "x", Amount: usd(1)})
			return err
		}(),
	} {
		if !errors.Is(err, kernel.ErrNotFound) {
			t.Errorf("got %v", err)
		}
	}
	h.add("june")
	if got := len(h.ledger()); got != 6 { // The rent has another side.
		t.Errorf("%d transactions", got)
	}
}

// Everything is one commit, so a reloaded app undoes it from the history as well.
func TestAnImportThatWasUndoneCanBeAddedAgain(t *testing.T) {
	h := newHome(t)
	r := h.read("june", "checking", june)
	added, err := h.s.Add(t.Context(), "june", r.Stamp)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := h.Kernel.Undo(t.Context(), added); err != nil {
		t.Fatal(err)
	}
	h.want()
	h.add("june")
	h.want(juneBooked...)
}
