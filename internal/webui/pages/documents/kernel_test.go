// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package documents_test

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/documents"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/kernelread/aidesk"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/settings"
	page "github.com/monstercameron/CashFlux/internal/webui/pages/documents"
	"github.com/monstercameron/CashFlux/internal/webui/webuitest"
)

// household has a checking account in which one payment was typed in by hand.
func household(t *testing.T) *webuitest.App {
	t.Helper()
	app := webuitest.New(t)
	f := app.Fixture
	f.Clock.Set(time.Date(2026, 7, 10, 10, 0, 0, 0, time.UTC))
	kerneltest.Seed(t, f, kernel.Accounts, domain.Account{
		ID: "checking", Name: "Checking", Type: domain.TypeChecking, Class: domain.ClassAsset, OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared,
		Currency: "USD", OpeningBalance: money.New(1000_00, "USD"),
	})
	kerneltest.Seed(t, f, kernel.Transactions, domain.Transaction{
		ID: "typed", AccountID: "checking", Date: time.Date(2026, 7, 3, 0, 0, 0, 0, time.UTC), Payee: "Blue Bottle", Desc: "Blue Bottle",
		Amount: money.New(-5_50, "USD"), Source: domain.TxnSourceManual,
	})
	f.Store.Write(t, "settings", "app", settings.Settings{BaseCurrency: "USD"})
	return app
}

const bankFile = "Date,Description,Amount\n2026-07-03,SQ *BLUE BOTTLE 123,-5.50\n2026-07-04,Corner Market,-42.10\n2026-07-05,City Power,-84.18\n"

func booked(t *testing.T, f *webuitest.App) int {
	t.Helper()
	return len(kerneltest.All(t, f.Fixture, kernel.Transactions))
}

func TestAFileIsReadAnsweredAddedAndTakenBackInTheBooks(t *testing.T) {
	f := household(t)
	s := f.Open(t, "/documents", "/documents?open=new&account=checking", page.Page(documents.New(f.Kernel)), page.Copy)
	s.Fill("Lines from your bank, a receipt or an order", bankFile)
	s.Press("button", "Read this text")
	shows(s, "What becomes of the 3 lines in the file", "1 line needs an answer.")
	if got := booked(t, f); got != 1 {
		t.Fatalf("reading alone left %d transactions, not 1", got)
	}
	s.Press("button", "Next question")
	shows(s, "Is it the same payment?")
	s.Press("button", "Same payment")
	hides(s, "1 line needs an answer.")
	s.Press("button", "Add 2 transactions")
	shows(s, "2 transactions added")
	if got := booked(t, f); got != 3 {
		t.Fatalf("%d transactions after adding, not 3", got)
	}
	s.Press("button", "Undo")
	s.WaitFor("the books as they were", func() bool { return booked(t, f) == 1 })
	shows(s, "Undone", "Add 2 transactions")
}

func TestTheSameFileIsNotAddedTwice(t *testing.T) {
	f := household(t)
	area := documents.New(f.Kernel)
	file := documents.File{Name: "July.csv", Data: []byte(bankFile), AccountID: "checking"}
	if _, err := area.Read(t.Context(), "first", file); err != nil {
		t.Fatal(err)
	}
	read, err := area.Review(t.Context(), "first")
	if err != nil {
		t.Fatal(err)
	}
	for _, line := range read.Lines.Need {
		if _, err := area.Decide(t.Context(), "first", documents.Decision{Kind: documents.Same}, line.ID); err != nil {
			t.Fatal(err)
		}
	}
	if read, err = area.Review(t.Context(), "first"); err != nil {
		t.Fatal(err)
	}
	if _, err := area.Add(t.Context(), "first", read.Stamp); err != nil {
		t.Fatal(err)
	}
	s := f.Open(t, "/documents", "/documents?open=new&account=checking", page.Page(area), page.Copy)
	s.Fill("Lines from your bank, a receipt or an order", bankFile)
	s.Press("button", "Read this text")
	shows(s, "This file was imported today")
	if got := booked(t, f); got != 3 {
		t.Errorf("%d transactions, not 3", got)
	}
}

func TestAFileWithoutAnAccountIsNotReady(t *testing.T) {
	f := household(t)
	area := documents.New(f.Kernel)
	file := documents.File{Name: "July.csv", Data: []byte("Date,Description,Amount\n2026-07-04,Corner Market,-42.10\n")}
	if _, err := area.Read(t.Context(), "first", file); err != nil {
		t.Fatal(err)
	}
	s := f.Open(t, "/documents", "/documents", page.Page(area), page.Copy)
	shows(s, "July.csv is not finished.", "Has a question about the file")
	hides(s, "ready to be added")
	hides(s, "Ready to be added")
}

func TestTheFirstReceiptBringsTheFilterForKinds(t *testing.T) {
	f := household(t)
	area := documents.New(f.Kernel)
	if _, err := area.Read(t.Context(), "first", documents.File{Name: "July.csv", Data: []byte(bankFile), AccountID: "checking"}); err != nil {
		t.Fatal(err)
	}
	s := f.Open(t, "/documents", "/documents", page.Page(area), page.Copy)
	shows(s, "July.csv")
	hides(s, "Kind of file")
	s.Press("button", "Import a file")
	s.Fill("Lines from your bank, a receipt or an order", "CORNER MARKET\n2026-07-08\nMilk 2.49\nBread 3.20\nTotal 5.69\n")
	s.Press("button", "Read this text")
	shows(s, "On the receipt")
	s.Press("link", "All imports")
	shows(s, "CORNER MARKET")
	s.Press("button", "Filters")
	shows(s, "Kind of file")
}

func bankList(number, lines string) string {
	return "<STMTTRNRS><STMTRS><CURDEF>USD<BANKACCTFROM><ACCTID>" + number + "</BANKACCTFROM><BANKTRANLIST>" + lines
}

const (
	bankHead = "OFXHEADER:100\n\n<OFX><BANKMSGSRSV1>"
	bankLine = "<STMTTRN><DTPOSTED>20260704<TRNAMT>-42.10<FITID>a<NAME>Corner Market</STMTTRN>"
	bankEnd  = "</BANKTRANLIST></STMTRS></STMTTRNRS>"
)

func TestAFileThatEndsTooEarlyIsAskedAbout(t *testing.T) {
	f := household(t)
	area := documents.New(f.Kernel)
	if _, err := area.Read(t.Context(), "cut", documents.File{Name: "July.ofx", Data: []byte(bankHead + bankList("1", bankLine)), AccountID: "checking"}); err != nil {
		t.Fatal(err)
	}
	s := f.Open(t, "/documents", "/documents?review=cut", page.Page(area), page.Copy)
	shows(s, "This file ends too early. It says nothing after Jul 4, so newer payments may be missing.", "Next question")
	hides(s, "Add 1 transaction")
	s.Press("button", "Go on with what is there")
	shows(s, "Add 1 transaction")
	s.Press("button", "Add 1 transaction")
	shows(s, "1 transaction added")
	if got := booked(t, f); got != 2 {
		t.Errorf("%d transactions, not 2", got)
	}
}

func TestAFileWithTwoAccountsSaysSo(t *testing.T) {
	f := household(t)
	s := f.Open(t, "/documents", "/documents?open=new", page.Page(documents.New(f.Kernel)), page.Copy)
	s.Fill("Lines from your bank, a receipt or an order", bankHead+bankList("1", bankLine)+bankEnd+bankList("2", bankLine)+bankEnd+"</BANKMSGSRSV1></OFX>")
	s.Press("button", "Read this text")
	shows(s, "This file has 1 more account. It waits in the list of imports.")
}

// What of a file was not read is said before it is added, and afterwards with its lines.
func TestTheReviewSaysWhatWasNotRead(t *testing.T) {
	f := household(t)
	area := documents.New(f.Kernel)
	text := "Opening,07/01/2026,500.00\nDate,Description,Amount\n2026-07-04,Corner Market,-42.10\n"
	if _, err := area.Read(t.Context(), "july", documents.File{Name: "July.csv", Data: []byte(text), AccountID: "checking"}); err != nil {
		t.Fatal(err)
	}
	const says = "Lines above the names of the columns that were not read: 1. The first one is “Opening,07/01/2026,500.00”."
	s := f.Open(t, "/documents", "/documents?review=july", page.Page(area), page.Copy)
	shows(s, says)
	s.Press("button", "Add 1 transaction")
	shows(s, "1 transaction added")
	s = f.Open(t, "/documents", "/documents?open=july", page.Page(area), page.Copy)
	shows(s, "Not read from this file", says)
}

// worker is a service that reads every file as the same statement.
type worker struct {
	answer string
	err    error
	before func()
	jobs   []aidesk.Job
}

func (w *worker) Terms(context.Context, aidesk.Job) (aidesk.Terms, error) {
	return aidesk.Terms{To: "one", Service: "OpenAI gpt-6.2-sol", Through: aidesk.OwnKey}, nil
}

func (w *worker) Send(_ context.Context, job aidesk.Job) (aidesk.Reply, error) {
	if w.before != nil {
		w.before()
	}
	w.jobs = append(w.jobs, job)
	if w.err != nil {
		return aidesk.Reply{Reached: !aidesk.Free(w.err)}, w.err
	}
	return aidesk.Reply{Text: w.answer, Reached: true}, nil
}

const (
	statementFile = "%PDF-1.4\n1 0 obj\n<<\n/Length 99\n>>\nstream\nBT\n(Statement 07/01/2026 to 07/08/2026) Tj\nET\nendstream\nendobj\n" +
		"2 0 obj\n<<\n/Length 40\n>>\nstream\nBT\n(07/04 Corner Market -42.10) Tj\nET\nendstream\nendobj\n%%EOF\n"
	statementAnswer = `{"kind":"statement","shop":"","day":"","total":"","currency":"","rows":[],"accounts":[{"name":"Checking","number":"","currency":"USD","from":"2026-07-01","to":"2026-07-08",
		"balance_at_start":"1000.00","balance_at_end":"873.72","rows":[{"day":"2026-07-04","text":"Corner Market","amount":"-42.10","category":"","currency":""}%s]}]}`
	powerRow = `,{"day":"2026-07-05","text":"City Power","amount":"-84.18","category":"","currency":""}`
)

func withStatement(t *testing.T, rows string) (*webuitest.App, documents.API, *worker) {
	t.Helper()
	f := household(t)
	w := &worker{answer: fmt.Sprintf(statementAnswer, rows)}
	area := documents.NewWithDesk(f.Kernel, aidesk.New(f.Kernel, w))
	out, err := area.Read(t.Context(), "july", documents.File{Name: "July.pdf", Data: []byte(statementFile), AccountID: "checking"})
	if err != nil || !out.ServiceToo {
		t.Fatalf("got %+v, %v", out, err)
	}
	return f, area, w
}

// A statement can be used the way the device read it, or be read by Smart+ first. Either way it is added as a
// whole and undone as a whole.
func TestAStatementIsReadWithSmart(t *testing.T) {
	f, area, w := withStatement(t, powerRow)
	s := f.Open(t, "/documents", "/documents?send=july", page.Page(area), page.Copy)
	shows(s, "1 line of July.pdf was read on this device.", "OpenAI gpt-6.2-sol, with your key", "Use what was read here")
	s.Press("button", "Read with Smart+")
	shows(s, "July.pdf has 2 new transactions for Checking.", "Its lines add up to the statement.")
	if len(w.jobs) != 1 || booked(t, f) != 1 {
		t.Fatalf("%d requests, %d transactions", len(w.jobs), booked(t, f))
	}
	s.Press("button", "Add 2 transactions")
	shows(s, "2 transactions added")
	if got := booked(t, f); got != 3 {
		t.Fatalf("%d transactions after adding, not 3", got)
	}
	s.Press("button", "Undo")
	s.WaitFor("the books as they were", func() bool { return booked(t, f) == 1 })
}

func TestAStatementIsUsedAsItWasReadHere(t *testing.T) {
	f, area, w := withStatement(t, powerRow)
	s := f.Open(t, "/documents", "/documents?send=july", page.Page(area), page.Copy)
	s.Press("button", "Use what was read here")
	shows(s, "July.pdf has 1 new transaction for Checking.", "Which day is 07/04?")
	s.Press("button", "Jul 4")
	shows(s, "Add 1 transaction")
	if len(w.jobs) != 0 {
		t.Error("it was sent")
	}
}

func TestLinesThatMissTheStatementAreNotAddedUnseen(t *testing.T) {
	f, area, _ := withStatement(t, "")
	s := f.Open(t, "/documents", "/documents?send=july", page.Page(area), page.Copy)
	s.Press("button", "Read with Smart+")
	shows(s, "These lines come to $84.18 more than the statement says.", "Next question", "Read again with Smart+", "Add a line")
	hides(s, "Add 1 transaction")
	s.Press("button", "Use them as they are")
	s.Press("button", "Add 1 transaction")
	shows(s, "1 transaction added")
	if got := booked(t, f); got != 2 {
		t.Errorf("%d transactions, not 2", got)
	}
}

func TestAStatementOfTwoAccountsSaysSoAndGivesTwoImports(t *testing.T) {
	f, area, w := withStatement(t, powerRow)
	kerneltest.Seed(t, f.Fixture, kernel.Accounts, domain.Account{
		ID: "savings", Name: "Savings", Type: domain.TypeSavings, Class: domain.ClassAsset, OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared,
		Currency: "USD", OpeningBalance: money.New(500_00, "USD"),
	})
	w.answer = `{"kind":"statement","shop":"","day":"","total":"","currency":"","rows":[],"accounts":[` +
		`{"name":"Checking","number":"","currency":"USD","from":"2026-07-01","to":"2026-07-08","balance_at_start":"1000.00","balance_at_end":"873.72",` +
		`"rows":[{"day":"2026-07-04","text":"Corner Market","amount":"-42.10","category":"","currency":""}` + powerRow + `]},` +
		`{"name":"Savings","number":"","currency":"USD","from":"2026-07-01","to":"2026-07-08","balance_at_start":"500.00","balance_at_end":"500.25",` +
		`"rows":[{"day":"2026-07-08","text":"Interest","amount":"0.25","category":"","currency":""}]}]}`
	s := f.Open(t, "/documents", "/documents?send=july", page.Page(area), page.Copy)
	s.Press("button", "Read with Smart+")
	shows(s, "This file has 1 more account. It waits in the list of imports.", "July.pdf has 2 new transactions for Checking.")
	if got := booked(t, f); got != 1 {
		t.Fatalf("%d transactions before adding, not 1", got)
	}
	s.Press("link", "All imports")
	shows(s, "2 imports are not finished.", "Checking", "Savings")
	if got := booked(t, f); got != 1 {
		t.Fatalf("%d transactions before adding, not 1", got)
	}
}

func TestAProtectedPDFNeedsAPassword(t *testing.T) {
	f := household(t)
	w := &worker{err: aidesk.ErrDeclined}
	area := documents.NewWithDesk(f.Kernel, aidesk.New(f.Kernel, w))
	locked := strings.Replace(statementFile, "%%EOF", "trailer << /Encrypt 9 0 R >>\n%%EOF", 1)
	out, err := area.Read(t.Context(), "locked", documents.File{Name: "Locked.pdf", Data: []byte(locked), AccountID: "checking"})
	if err != nil || !out.NeedsService {
		t.Fatalf("got %+v, %v", out, err)
	}
	s := f.Open(t, "/documents", "/documents?send=locked", page.Page(area), page.Copy)
	shows(s, "Locked.pdf is protected, so it cannot be read here. Smart+ can read it if it opens without a password.")
	s.Press("button", "Read with Smart+")
	shows(s, "Locked.pdf is protected by a password. Save it without one and try again.")
	if got := booked(t, f); got != 1 {
		t.Fatalf("%d transactions after a locked PDF, not 1", got)
	}
}

func TestAnAnswerThatIsTooLongLeavesTheBooksUnchanged(t *testing.T) {
	f, area, w := withStatement(t, powerRow)
	w.err = aidesk.ErrLong
	s := f.Open(t, "/documents", "/documents?send=july", page.Page(area), page.Copy)
	s.Press("button", "Read with Smart+")
	shows(s, "July.pdf is too long to be read at once. Download a shorter time and import that.")
	if got := booked(t, f); got != 1 {
		t.Fatalf("%d transactions after a long answer, not 1", got)
	}
	s.Press("button", "Use what was read here")
	shows(s, "July.pdf has 1 new transaction for Checking.")
	if got := booked(t, f); got != 1 {
		t.Fatalf("%d transactions before adding, not 1", got)
	}
}

func TestAnAnswerAfterSomebodyAnsweredLeavesTheBooksUnchanged(t *testing.T) {
	f, area, w := withStatement(t, powerRow)
	kerneltest.Seed(t, f.Fixture, kernel.Categories, domain.Category{ID: "food", Name: "Groceries", Kind: domain.KindExpense})
	before, err := area.Review(t.Context(), "july")
	if err != nil || len(before.Lines.New) != 1 {
		t.Fatalf("got %+v, %v", before.Lines.New, err)
	}
	lineID := before.Lines.New[0].ID
	w.before = func() {
		w.before = nil
		if _, err := area.Categorize(t.Context(), "july", "food", lineID); err != nil {
			t.Error(err)
		}
	}
	s := f.Open(t, "/documents", "/documents?send=july", page.Page(area), page.Copy)
	s.Press("button", "Read with Smart+")
	shows(s, "July.pdf was changed while the AI service was reading it. Nothing was replaced. Have it read again if you still want to.")
	if got := booked(t, f); got != 1 {
		t.Fatalf("%d transactions after a late answer, not 1", got)
	}
	review, err := area.Review(t.Context(), "july")
	if err != nil {
		t.Fatal(err)
	}
	if review.Counts.Lines != 1 || len(review.Lines.New) != 1 || review.Lines.New[0].ID != lineID || review.Lines.New[0].CategoryID != "food" {
		t.Fatalf("the earlier answer was lost: %+v, %+v", review.Counts, review.Lines.New)
	}
}

func TestReadAgainWithSmartReplacesTheLines(t *testing.T) {
	f, area, w := withStatement(t, "")
	s := f.Open(t, "/documents", "/documents?send=july", page.Page(area), page.Copy)
	s.Press("button", "Read with Smart+")
	shows(s, "These lines come to $84.18 more than the statement says.", "Read again with Smart+")
	if got := booked(t, f); got != 1 {
		t.Fatalf("%d transactions after the first reading, not 1", got)
	}
	w.answer = fmt.Sprintf(statementAnswer, powerRow)
	s.Press("button", "Read again with Smart+")
	shows(s, "1 line of July.pdf was read by OpenAI gpt-6.2-sol.", "Read with Smart+")
	hides(s, "How are purchases written")
	s.Press("button", "Read with Smart+")
	shows(s, "July.pdf has 2 new transactions for Checking.", "Its lines add up to the statement.", "Add 2 transactions")
	if len(w.jobs) != 2 || !w.jobs[1].Careful || booked(t, f) != 1 {
		t.Fatalf("%d jobs (careful %v), %d transactions", len(w.jobs), w.jobs[1].Careful, booked(t, f))
	}
}

func TestCSVGoesToSendStepInSmartModeAndReviewWithoutIt(t *testing.T) {
	f := household(t)
	w := &worker{answer: fmt.Sprintf(statementAnswer, powerRow)}
	area := documents.NewWithDesk(f.Kernel, aidesk.New(f.Kernel, w))

	// In smart mode: CSV leads to send step (AskRead offer with whyAgain), nothing sent yet.
	smart := f.Open(t, "/documents", "/documents?open=new&smart=yes&account=checking", page.Page(area), page.Copy)
	shows(smart, "Import a statement with Smart+")
	smart.Fill("Lines from your bank, a receipt or an order", bankFile)
	smart.Press("button", "Read this text")
	shows(smart, "were read on this device", "Read with Smart+", "Use what was read here")
	if len(w.jobs) != 0 {
		t.Fatalf("sent %d jobs before user agreed", len(w.jobs))
	}

	// Without smart mode: CSV goes directly to review.
	f2 := household(t)
	area2 := documents.NewWithDesk(f2.Kernel, aidesk.New(f2.Kernel, &worker{answer: fmt.Sprintf(statementAnswer, powerRow)}))
	plain := f2.Open(t, "/documents", "/documents?open=new&account=checking", page.Page(area2), page.Copy)
	shows(plain, "Import a file")
	plain.Fill("Lines from your bank, a receipt or an order", bankFile)
	plain.Press("button", "Read this text")
	shows(plain, "What becomes of the 3 lines in the file")
	hides(plain, "Read with Smart+")
}

func TestSmartModeAlreadyImportedFinishedFileOpensDetails(t *testing.T) {
	f := household(t)
	w := &worker{answer: fmt.Sprintf(statementAnswer, powerRow)}
	area := documents.NewWithDesk(f.Kernel, aidesk.New(f.Kernel, w))
	if _, err := area.Read(t.Context(), "first", documents.File{Name: "July.csv", Data: []byte(bankFile), AccountID: "checking"}); err != nil {
		t.Fatal(err)
	}
	read, err := area.Review(t.Context(), "first")
	if err != nil {
		t.Fatal(err)
	}
	for _, line := range read.Lines.Need {
		if _, err := area.Decide(t.Context(), "first", documents.Decision{Kind: documents.Same}, line.ID); err != nil {
			t.Fatal(err)
		}
	}
	if read, err = area.Review(t.Context(), "first"); err != nil {
		t.Fatal(err)
	}
	if _, err := area.Add(t.Context(), "first", read.Stamp); err != nil {
		t.Fatal(err)
	}

	s := f.Open(t, "/documents", "/documents?open=new&smart=yes&account=checking", page.Page(area), page.Copy)
	s.Fill("Lines from your bank, a receipt or an order", bankFile)
	s.Press("button", "Read this text")
	shows(s, "This file was imported today", "2 transactions were added today.")
	hides(s, "Read with Smart+")
	if len(w.jobs) != 0 {
		t.Fatalf("sent %d jobs for already-finished file", len(w.jobs))
	}
}

// The menu of a receipt offers the accounts in its currency. When there is none, a sentence says so instead of an empty
// menu.
func TestPaidFromOffersAccountsInTheCurrencyOfTheReceipt(t *testing.T) {
	f := household(t)
	area := documents.New(f.Kernel)
	for id, sign := range map[string]string{"dollars": "$", "pounds": "£"} {
		text := "CORNER MARKET\n2026-07-08\nMilk " + sign + "2.49\nBread " + sign + "3.20\nTotal " + sign + "5.69\n"
		if _, err := area.Read(t.Context(), id, documents.File{Name: id + ".txt", Data: []byte(text)}); err != nil {
			t.Fatal(err)
		}
	}
	none := "It was paid in GBP, and you have no account in GBP."
	for id, offered := range map[string]bool{"dollars": true, "pounds": false} {
		s := f.Open(t, "/documents", "/documents?review="+id, page.Page(area), page.Copy)
		s.Press("button", "Next question")
		if shows(s, "Wait for the bank"); offered {
			hides(s, "you have no account in")
			for _, button := range s.QueryAll("button") {
				if strings.HasPrefix(button.Text(), "More") {
					button.Click()
				}
			}
			shows(s, "Paid from")
			s.Press("menuitem", "Checking")
			shows(s, "Add receipt")
		} else {
			shows(s, none)
			hides(s, "Paid from")
		}
	}
}
