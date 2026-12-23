// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package documents_test

import (
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/documents"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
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
