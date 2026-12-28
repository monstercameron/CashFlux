// SPDX-License-Identifier: MIT

package apphost_test

import (
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/accountedit"
	"github.com/monstercameron/CashFlux/internal/dedupe"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/accounts"
	"github.com/monstercameron/CashFlux/internal/kernel/categories"
	"github.com/monstercameron/CashFlux/internal/kernel/documents"
	"github.com/monstercameron/CashFlux/internal/kernel/duplicates"
	"github.com/monstercameron/CashFlux/internal/kernel/reports"
	"github.com/monstercameron/CashFlux/internal/kernel/transactions"
	"github.com/monstercameron/CashFlux/internal/money"
)

const (
	rentCSV = "Date,Description,Amount\n2026-09-03,RENT MARKET ST,-900.00\n2026-09-05,TEA,-4.00\n"
	rentOFX = "OFXHEADER:100\n\n<OFX><SIGNONMSGSRSV1></SIGNONMSGSRSV1><BANKMSGSRSV1><STMTTRNRS><STMTRS><CURDEF>USD<BANKACCTFROM><ACCTID>9</BANKACCTFROM><BANKTRANLIST>" +
		"<STMTTRN><TRNTYPE>OTHER<DTPOSTED>20260903<TRNAMT>-900.00<FITID>n1<NAME>RENT MARKET ST</STMTTRN>" +
		"<STMTTRN><TRNTYPE>OTHER<DTPOSTED>20260905<TRNAMT>-4.00<FITID>n2<NAME>TEA</STMTTRN></BANKTRANLIST></STMTRS></STMTTRNRS></BANKMSGSRSV1></OFX>"
)

func sept(d int) time.Time { return time.Date(2026, 9, d, 0, 0, 0, 0, time.UTC) }

func (e *c52Env) done(_ kernel.Receipt, err error) {
	e.t.Helper()
	if err != nil {
		e.t.Fatal(err)
	}
}

func (e *c52Env) readFile(id, data string) documents.Review {
	e.t.Helper()
	if _, err := e.host.Documents.Read(e.ctx, id, documents.File{Name: id, AccountID: "a", Data: []byte(data)}); err != nil {
		e.t.Fatal(err)
	}
	r, err := e.host.Documents.Review(e.ctx, id)
	if err != nil {
		e.t.Fatal(err)
	}
	return r
}

func (e *c52Env) addFile(id string) {
	e.t.Helper()
	r, err := e.host.Documents.Review(e.ctx, id)
	if err != nil {
		e.t.Fatal(err)
	}
	e.done(e.host.Documents.Add(e.ctx, id, r.Stamp))
}

// holds compares the balance and the spending of September with what the bank says.
func (e *c52Env) holds(where string, want int64) {
	e.t.Helper()
	b, err := e.host.Accounts.Balance(e.ctx, "a")
	if err != nil {
		e.t.Fatal(err)
	}
	p, err := e.host.Reports.Page(e.ctx, reports.View{Time: reports.Time{Kind: reports.Month, From: sept(1)}})
	if err != nil {
		e.t.Fatal(err)
	}
	if b.Now.Amount != want || p.Out.Amount.Amount != 1000_00-want {
		e.t.Errorf("%s: Checking holds %v and Reports says %v was spent, want %d left", where, b.Now, p.Out.Amount, want)
	}
}

// rentHome is a household with $1,000.00 whose rent of September 3 was typed in for September 1.
func rentHome(t *testing.T) *c52Env {
	e := newC52Env(t, sept(30))
	e.done(e.host.Accounts.Add(e.ctx, accounts.Draft{ID: "a", Details: accountedit.Details{Name: "Checking", Type: domain.TypeChecking, Currency: "USD", OwnerID: domain.GroupOwnerID},
		Start: &accounts.Start{Amount: money.New(1000_00, "USD")}}))
	e.done(e.host.Categories.Add(e.ctx, categories.Draft{ID: "rent", Name: "Rent", Kind: categories.Spending}))
	amount := money.New(900_00, "USD")
	e.done(e.host.Transactions.Add(e.ctx, transactions.Draft{ID: "rent", AccountID: "a", Day: sept(1), Payee: "Landlord", Amount: &amount, CategoryID: "rent"}))
	return e
}

// The bank gives the same days as CSV and as OFX. The rent was typed in for another day, or moved by hand.
func TestASecondFormatBooksNothingAgain(t *testing.T) {
	for name, files := range map[string][2]string{"CSV, then OFX": {rentCSV, rentOFX}, "OFX, then CSV": {rentOFX, rentCSV}, "CSV, then CSV": {rentCSV, rentCSV + "2026-09-06,BUS,0.00\n"}} {
		for _, moved := range []bool{false, true} {
			e := rentHome(t)
			r := e.readFile("one", files[0])
			e.done(e.host.Documents.Decide(e.ctx, "one", documents.Decision{Kind: documents.Same}, r.Lines.Need[0].ID))
			e.addFile("one")
			if moved {
				f, err := e.host.Transactions.Form(e.ctx, "rent", transactions.Seed{})
				if err != nil {
					t.Fatal(err)
				}
				f.Edit.Day, f.Edit.Payee = sept(20), "Mr. Smith"
				e.done(e.host.Transactions.Edit(e.ctx, f.Edit))
			}
			if r = e.readFile("two", files[1]); r.Counts.New != 0 || r.Counts.Here != 2 {
				t.Errorf("%s, moved %v: %+v", name, moved, r.Counts)
			}
			for _, l := range r.Lines.Need {
				e.done(e.host.Documents.Decide(e.ctx, "two", documents.Decision{Kind: documents.Leave}, l.ID))
			}
			e.addFile("two")
			e.holds(name, 96_00)
		}
	}
}

// Before that was known, the second file booked the rent again. Duplicates finds the two, and puts it right.
func TestDuplicatesFindsWhatASecondFormatBooked(t *testing.T) {
	e := rentHome(t)
	r := e.readFile("one", rentCSV)
	e.done(e.host.Documents.Decide(e.ctx, "one", documents.Decision{Kind: documents.Same}, r.Lines.Need[0].ID))
	e.addFile("one")
	f, err := e.host.Transactions.Form(e.ctx, "rent", transactions.Seed{})
	if err != nil {
		t.Fatal(err)
	}
	f.Edit.Day = sept(20)
	e.done(e.host.Transactions.Edit(e.ctx, f.Edit))
	// The earlier version booked the line. Under another name it still is, once a person says so.
	r = e.readFile("two", strings.Replace(rentOFX, "RENT MARKET ST", "SOMETHING ELSE", 1))
	e.done(e.host.Documents.Decide(e.ctx, "two", documents.Decision{Kind: documents.Separate}, r.Lines.Need[0].ID))
	e.addFile("two")
	const lines = "cashflux:import-lines:two"
	raw, _, err := e.app.Store().GetKV(lines)
	if err != nil {
		t.Fatal(err)
	}
	if err := e.app.Store().SetKV(lines, strings.ReplaceAll(raw, "SOMETHING ELSE", "RENT MARKET ST")); err != nil {
		t.Fatal(err)
	}
	// It asked nothing, so there was no answer that Duplicates could know.
	answers, err := e.app.Store().KVWithPrefix(dedupe.ApartName(""))
	if err != nil || len(answers) != 2 {
		t.Fatalf("the answer was not remembered for both: %v, %v", answers, err)
	}
	for name := range answers {
		if err := e.app.Store().DeleteKV(name); err != nil {
			t.Fatal(err)
		}
	}
	e.holds("booked twice", -804_00)

	page, err := e.host.Duplicates.Page(e.ctx, duplicates.View{})
	if err != nil || len(page.Likely) != 1 || page.Likely[0].Why != duplicates.WhyTypedAndFile {
		t.Fatalf("got %+v, %v", page, err)
	}
	c, err := e.host.Duplicates.Compare(e.ctx, page.Likely[0].ID, nil)
	if err != nil {
		t.Fatal(err)
	}
	right := map[duplicates.Field]string{}
	for _, q := range c.Questions {
		right[q.Field] = "rent"
	}
	e.done(e.host.Duplicates.Merge(e.ctx, duplicates.Merge{Group: page.Likely[0].Entries, TickedIDs: c.Ticked, Right: right}))
	e.holds("merged", 96_00)
	if r = e.readFile("three", rentCSV+"2026-09-06,BUS,-1.00\n"); r.Counts.New != 1 || r.Counts.Here != 2 {
		t.Errorf("after merging: %+v", r.Counts)
	}
}
