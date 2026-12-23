// SPDX-License-Identifier: MIT

package documents

import (
	"slices"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
)

// Suggested categories stay proposals until a person accepts or changes them. Unaccepted proposals are
// never booked and never mark a payment as reviewed; accepting or choosing sets Reviewed.
func TestSuggestedCategoriesStayProposalsUntilAccepted(t *testing.T) {
	h, s := newHome(t).withService()
	h.read("june", "checking", "06/15/2026,ZORP,-9.00\n06/16/2026,QUUX,-7.00\n06/17/2026,BLIP,-4.00\n")
	s.answer = `{"items":[{"i":0,"category":"Food"},{"i":1,"category":"Food"},{"i":2,"category":"Home"}]}`
	if _, err := h.s.ReadWithService(t.Context(), "june", h.offer("june", AskCategories).Agreed); err != nil {
		t.Fatal(err)
	}
	r := h.review("june")
	if r.NoCategory != 3 || r.Lines.New[0].CategoryID != "" || r.Lines.New[0].ProposedCategoryID != "food" || r.Lines.New[0].ProposedCategory != "Food" {
		t.Fatalf("after suggestions: NoCategory=%d, lines=%+v", r.NoCategory, r.Lines.New)
	}
	// Accept line 1, edit line 2 to another category, leave line 3 unaccepted.
	h.ok(h.s.Categorize(t.Context(), "june", r.Lines.New[0].ProposedCategoryID, r.Lines.New[0].ID))
	amt := usd(-7_00)
	h.ok(h.s.EditLine(t.Context(), "june", LineEdit{ID: r.Lines.New[1].ID, Day: on(time.June, 16), Text: "QUUX", Amount: &amt, CategoryID: "home"}))
	r = h.review("june")
	if r.NoCategory != 1 || r.Lines.New[0].CategoryID != "food" || r.Lines.New[0].ProposedCategoryID != "" ||
		r.Lines.New[1].CategoryID != "home" || r.Lines.New[1].ProposedCategoryID != "" ||
		r.Lines.New[2].CategoryID != "" || r.Lines.New[2].ProposedCategoryID != "home" {
		t.Fatalf("after accept and edit: NoCategory=%d, lines=%+v", r.NoCategory, r.Lines.New)
	}
	h.add("june")
	byDesc := map[string]struct {
		cat      string
		reviewed bool
	}{}
	for _, tx := range kerneltest.All(t, h.Fixture, kernel.Transactions) {
		if tx.SourceDocID == "june" {
			byDesc[tx.Desc] = struct {
				cat      string
				reviewed bool
			}{tx.CategoryID, tx.Reviewed}
		}
	}
	if byDesc["ZORP"].cat != "food" || !byDesc["ZORP"].reviewed {
		t.Errorf("accepted proposal: %+v", byDesc["ZORP"])
	}
	if byDesc["QUUX"].cat != "home" || !byDesc["QUUX"].reviewed {
		t.Errorf("edited line: %+v", byDesc["QUUX"])
	}
	if byDesc["BLIP"].cat != "" || byDesc["BLIP"].reviewed {
		t.Errorf("unaccepted proposal was booked or marked reviewed: %+v", byDesc["BLIP"])
	}
}

// A statement read by an AI service keeps its categories as proposals and never writes them as a file
// category column. Unaccepted proposals book with no category and Reviewed=false.
func TestStatementServiceCategoriesStayProposals(t *testing.T) {
	h, s := newHome(t).withService()
	s.answer = `{"kind":"statement","shop":"","day":"","total":"","currency":"USD","balance_at_start":"","balance_at_end":"",
		"rows":[{"day":"2026-06-03","text":"CAFE ONE","amount":"-5.00","category":"Food","currency":"USD"},{"day":"2026-06-04","text":"CAFE TWO","amount":"-6.00","category":"Food","currency":"USD"}]}`
	if _, err := h.s.Read(t.Context(), "scan", File{Name: "stmt.png", MIME: "image/png", Data: picture}); err != nil {
		t.Fatal(err)
	}
	if _, err := h.s.ReadWithService(t.Context(), "scan", h.offer("scan", AskRead).Agreed); err != nil {
		t.Fatal(err)
	}
	h.ok(h.s.Answer(t.Context(), "scan", QuestionAccount, "checking"))
	r := h.review("scan")
	if r.NoCategory != 2 || r.Lines.New[0].CategoryID != "" || r.Lines.New[0].ProposedCategoryID != "food" {
		t.Fatalf("after AI read: NoCategory=%d, lines=%+v", r.NoCategory, r.Lines.New)
	}
	// Accept only the first line.
	h.ok(h.s.Categorize(t.Context(), "scan", "food", r.Lines.New[0].ID))
	h.add("scan")
	for _, tx := range kerneltest.All(t, h.Fixture, kernel.Transactions) {
		if tx.SourceDocID != "scan" {
			continue
		}
		switch tx.Desc {
		case "CAFE ONE":
			if tx.CategoryID != "food" || !tx.Reviewed {
				t.Errorf("accepted statement line: cat=%q reviewed=%v", tx.CategoryID, tx.Reviewed)
			}
		case "CAFE TWO":
			if tx.CategoryID != "" || tx.Reviewed {
				t.Errorf("unaccepted statement line: cat=%q reviewed=%v", tx.CategoryID, tx.Reviewed)
			}
		}
	}
}

// A receipt read by an AI service keeps part categories as proposals until accepted. Booking without
// accepting does not book the proposed category; accepting books it and marks the payment reviewed.
func TestReceiptServiceCategoriesStayProposals(t *testing.T) {
	h, s := newHome(t).withService()
	s.answer = `{"kind":"receipt","shop":"Corner Market","day":"2026-06-14","total":"4.50","currency":"USD","balance_at_start":"","balance_at_end":"",
		"rows":[{"day":"","text":"Bread","amount":"4.50","category":"Food","currency":""}]}`
	if _, err := h.s.Read(t.Context(), "r1", File{Name: "r1.png", MIME: "image/png", Data: picture}); err != nil {
		t.Fatal(err)
	}
	if _, err := h.s.ReadWithService(t.Context(), "r1", h.offer("r1", AskRead).Agreed); err != nil {
		t.Fatal(err)
	}
	r := h.review("r1")
	if r.Receipt == nil || len(r.Receipt.Lines) != 1 || r.Receipt.Lines[0].CategoryID != "" || r.Receipt.Lines[0].ProposedCategoryID != "food" {
		t.Fatalf("receipt proposal: %+v", r.Receipt)
	}
	h.decide("r1", Decision{Kind: Paid, AccountID: "checking"}, r.Lines.Need[0].ID)
	h.add("r1")
	for _, tx := range kerneltest.All(t, h.Fixture, kernel.Transactions) {
		if tx.SourceDocID == "r1" && (tx.CategoryID != "" || tx.HasSplits()) {
			t.Errorf("unaccepted receipt proposal was booked: cat=%q splits=%v", tx.CategoryID, tx.Splits)
		}
	}

	// A second receipt where the person accepts the proposal books the category and marks it reviewed.
	s.answer = `{"kind":"receipt","shop":"Corner Market","day":"2026-06-15","total":"5.50","currency":"USD","balance_at_start":"","balance_at_end":"",
		"rows":[{"day":"","text":"Bread","amount":"5.50","category":"Food","currency":""}]}`
	if _, err := h.s.Read(t.Context(), "r2", File{Name: "r2.png", MIME: "image/png", Data: append(slices.Clone(picture), '2')}); err != nil {
		t.Fatal(err)
	}
	if _, err := h.s.ReadWithService(t.Context(), "r2", h.offer("r2", AskRead).Agreed); err != nil {
		t.Fatal(err)
	}
	r2 := h.review("r2")
	h.ok(h.s.Categorize(t.Context(), "r2", r2.Receipt.Lines[0].ProposedCategoryID, r2.Receipt.Lines[0].ID))
	r2 = h.review("r2")
	if r2.Receipt.Lines[0].CategoryID != "food" || r2.Receipt.Lines[0].ProposedCategoryID != "" {
		t.Fatalf("after accepting receipt proposal: %+v", r2.Receipt.Lines[0])
	}
	h.decide("r2", Decision{Kind: Paid, AccountID: "checking"}, r2.Lines.Need[0].ID)
	h.add("r2")
	found := false
	for _, tx := range kerneltest.All(t, h.Fixture, kernel.Transactions) {
		if tx.SourceDocID == "r2" {
			found = true
			if tx.CategoryID != "food" || !tx.Reviewed {
				t.Errorf("accepted receipt proposal: cat=%q reviewed=%v", tx.CategoryID, tx.Reviewed)
			}
		}
	}
	if !found {
		t.Error("accepted receipt payment was not booked")
	}

	// Editing a receipt part clears its proposal too.
	s.answer = `{"kind":"receipt","shop":"Corner Market","day":"2026-06-16","total":"6.50","currency":"USD","balance_at_start":"","balance_at_end":"",
		"rows":[{"day":"","text":"Bread","amount":"6.50","category":"Food","currency":""}]}`
	if _, err := h.s.Read(t.Context(), "r3", File{Name: "r3.png", MIME: "image/png", Data: append(slices.Clone(picture), '3')}); err != nil {
		t.Fatal(err)
	}
	if _, err := h.s.ReadWithService(t.Context(), "r3", h.offer("r3", AskRead).Agreed); err != nil {
		t.Fatal(err)
	}
	r3 := h.review("r3")
	partAmt := usd(6_50)
	h.ok(h.s.EditLine(t.Context(), "r3", LineEdit{ID: r3.Receipt.Lines[0].ID, Text: "Bread", Amount: &partAmt, CategoryID: "home"}))
	r3 = h.review("r3")
	if r3.Receipt.Lines[0].CategoryID != "home" || r3.Receipt.Lines[0].ProposedCategoryID != "" {
		t.Fatalf("after editing receipt part: %+v", r3.Receipt.Lines[0])
	}
}
