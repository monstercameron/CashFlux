// SPDX-License-Identifier: MIT

package documents

import (
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/dedupe"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/importtrail"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/staging"
)

// earlier is a payment that the page before this one imported on June 15. Its file wrote it as BLUE
// BOTTLE, and a person has named it Coffee since.
func (h home) earlier(id, account, importID string, amount int64) {
	h.Helper()
	h.change(id, func(x *domain.Transaction) {
		x.AccountID, x.Date, x.Desc, x.Payee, x.Amount = account, on(time.June, 15), "BLUE BOTTLE", "Coffee", money.New(amount, "USD")
		x.Source, x.SourceDocID = domain.TxnSourceImported, importID
	})
}

// left stores an import of that page with its trail: the transactions of its equal lines in the file.
func (h home) left(importID, account string, fileAmount int64, ids ...string) {
	h.Helper()
	kerneltest.Seed(h, h.Fixture, kernel.Documents, domain.Document{
		ID: importID, Kind: domain.DocCSV, AccountID: account, UploadedAt: on(time.June, 30), Status: domain.DocImported, RowCount: len(ids), RowsLinked: true,
	})
	line := dedupe.Key(domain.Transaction{AccountID: account, Date: on(time.June, 15), Desc: "Blue Bottle", Amount: money.New(fileAmount, "USD")})
	var trail staging.Trail
	for _, id := range ids {
		trail = append(trail, staging.TrailEntry{Key: line, ID: id})
	}
	text, err := trail.Text()
	if err != nil {
		h.Fatal(err)
	}
	h.Store.Write(h, "appkv", staging.TrailPrefix+importID, text)
}

const coffee = "06/15/2026,BLUE BOTTLE,-5.50\n"

func TestALineOfAnImportFromBeforeIsKnown(t *testing.T) { // #617
	h := newHome(t)
	h.earlier("a", "checking", "old", -5_50)
	h.left("old", "checking", -5_50, "a")
	h.left("older", "checking", -5_50, "a") // had the same line
	// It was corrected in every way a line is compared by.
	h.change("a", func(x *domain.Transaction) {
		x.AccountID, x.Date, x.Desc, x.Amount = "savings", on(time.March, 1), "Coffee with Kim", money.New(-6_00, "USD")
	})
	r := h.read("june", "checking", coffee+coffee)
	if r.Counts != (Counts{Lines: 2, New: 1, Here: 1}) || r.Lines.Here[0].TransactionID != "a" {
		t.Fatalf("one payment stands for one line: got %+v", r.Lines)
	}
	// Leaving out the other one does not make this one new.
	if left := h.decide("june", Decision{Kind: Leave}, r.Lines.New[0].ID); left.Counts != (Counts{Lines: 2, Here: 1, Left: 1}) {
		t.Errorf("got %+v", left.Counts)
	}
	h.decide("june", Decision{Kind: Again}, r.Lines.New[0].ID)
	h.add("june")
	// Now this import knows both lines, and the trail does not count for a third one.
	if r = h.read("july", "checking", coffee+coffee+coffee); r.Counts != (Counts{Lines: 3, New: 1, Here: 2}) {
		t.Errorf("got %+v", r.Counts)
	}
}

func TestTheSignOfTheFileFindsTheEarlierLine(t *testing.T) { // #617
	h := newHome(t)
	h.earlier("a", "card", "old", -45_99)
	h.left("old", "card", 45_99, "a")
	h.read("card", "card", "06/15/2026,BLUE BOTTLE,45.99\n06/20/2026,PAYMENT THANK YOU,-20.00\n")
	h.ok(h.s.Answer(t.Context(), "card", QuestionSign, SignPlus))
	if r := h.review("card"); r.Counts.Here != 1 || r.Lines.Here[0].TransactionID != "a" {
		t.Errorf("got %+v", r.Lines)
	}
}

func TestAnEarlierPaymentThatWasMergedOrDeleted(t *testing.T) { // #617
	h := newHome(t)
	h.earlier("a", "checking", "old", -5_50)
	h.earlier("b", "checking", "old", -5_50)
	h.earlier("typed", "savings", "", -5_50)
	h.left("old", "checking", -5_50, "a", "b")
	merged, err := importtrail.Gone{At: on(time.June, 20), Into: "typed"}.Text()
	if err != nil {
		t.Fatal(err)
	}
	h.Store.Write(t, "appkv", importtrail.Name("a"), merged)
	h.change("a", nil)
	h.Clock.Set(on(time.July, 2))
	h.change("b", nil)
	r := h.read("june", "checking", coffee+coffee)
	if r.Counts != (Counts{Lines: 2, Here: 1, Need: 1}) || r.Lines.Here[0].TransactionID != "typed" {
		t.Fatalf("got %+v", r.Lines)
	}
	if l := r.Lines.Need[0]; l.Doubt != DoubtDeleted || !l.Deleted.Equal(on(time.July, 2)) {
		t.Errorf("got %+v", l)
	}
	// A line that was left out takes its place all the same.
	if r = h.decide("june", Decision{Kind: Leave}, r.Lines.Need[0].ID); r.Counts != (Counts{Lines: 2, Here: 1, Left: 1}) {
		t.Errorf("got %+v", r.Counts)
	}
}

func TestAnEarlierImportThatWasTakenBackCanBeRepeated(t *testing.T) { // #617
	h := newHome(t)
	// The old page put back the data from before: nothing is there, and nobody deleted anything.
	h.left("restored", "checking", -5_50, "x")
	if r := h.read("one", "checking", coffee); r.Counts.New != 1 {
		t.Errorf("after restoring: got %+v", r.Counts)
	}
	h.ok(h.s.Discard(t.Context(), "one"))

	// This page takes an import back that had found one of its lines there already.
	h.earlier("a", "savings", "", -5_50)
	h.earlier("b", "checking", "old", -5_50)
	h.left("old", "checking", -5_50, "a", "b")
	h.ok(h.s.TakeBack(t.Context(), "old", ChangedRemove))
	if r := h.read("two", "checking", coffee+coffee); r.Counts != (Counts{Lines: 2, New: 1, Here: 1}) || r.Lines.Here[0].TransactionID != "a" {
		t.Errorf("after taking back: got %+v", r.Lines)
	}
}

func TestATrailThatCannotBeReadStopsOnlyTakingBack(t *testing.T) {
	h := newHome(t)
	h.left("old", "checking", -5_50, "a")
	h.Store.Write(t, "appkv", staging.TrailPrefix+"old", "{")
	if _, err := h.s.Page(t.Context(), View{}); err != nil {
		t.Errorf("the trail of one import closes the page of all: %v", err)
	}
	if _, err := h.s.TakeBack(t.Context(), "old", ChangedRemove); err == nil {
		t.Error("an import with a damaged trail was taken back")
	}
}

func TestTakingBackAnEarlierImportKeepsHandEditedTransactions(t *testing.T) { // #621
	h := newHome(t)
	h.earlier("same", "checking", "old", -5_50)
	h.earlier("edited", "checking", "old", -12_00)
	h.earlier("manual", "checking", "", -3_00)
	all := kerneltest.All(t, h.Fixture, kernel.Transactions)
	prints := map[string]string{}
	for _, x := range all {
		prints[x.ID] = importtrail.Print(x)
	}
	kerneltest.Seed(t, h.Fixture, kernel.Documents, domain.Document{
		ID: "old", Kind: domain.DocCSV, AccountID: "checking", UploadedAt: on(time.June, 30),
		Status: domain.DocImported, RowCount: 2, RowsLinked: true,
	})
	lineSame := dedupe.Key(domain.Transaction{AccountID: "checking", Date: on(time.June, 15), Desc: "BLUE BOTTLE", Amount: money.New(-5_50, "USD")})
	lineEdited := dedupe.Key(domain.Transaction{AccountID: "checking", Date: on(time.June, 15), Desc: "BLUE BOTTLE", Amount: money.New(-12_00, "USD")})
	text, err := staging.Trail{
		{Key: lineSame, ID: "same", Print: prints["same"]},
		{Key: lineEdited, ID: "edited", Print: prints["edited"]},
	}.Text()
	if err != nil {
		t.Fatal(err)
	}
	h.Store.Write(t, "appkv", staging.TrailPrefix+"old", text)

	h.change("edited", func(x *domain.Transaction) { x.Desc = "Lunch with friend" })
	d, err := h.s.Details(t.Context(), "old")
	if err != nil || d.Changed != 1 || !d.CanTakeBack {
		t.Fatalf("details: %+v err=%v", d, err)
	}
	_, err = h.s.TakeBack(t.Context(), "old", ChangedAsk)
	refused(t, err, ProblemChanged)

	receipt, err := h.s.TakeBack(t.Context(), "old", ChangedKeep)
	if err != nil {
		t.Fatal(err)
	}
	if len(receipt.Notices) != 1 || receipt.Notices[0].Code != NoticeTakenBack || receipt.Notices[0].Args[0] != 1 {
		t.Errorf("notices: %+v", receipt.Notices)
	}
	h.want("checking 06-15 Lunch with friend -12.00", "checking 06-15 BLUE BOTTLE -3.00")
	if after, err := h.s.Details(t.Context(), "old"); err != nil || after.CanTakeBack || after.TakenBackAt.IsZero() {
		t.Errorf("details after take-back: %+v err=%v", after, err)
	}
	// Undoing take-back brings the removed transaction back and restores ownership.
	if _, err := h.Kernel.Undo(t.Context(), receipt); err != nil {
		t.Fatal(err)
	}
	h.want("checking 06-15 BLUE BOTTLE -5.50", "checking 06-15 Lunch with friend -12.00", "checking 06-15 BLUE BOTTLE -3.00")
	if restored, err := h.s.Details(t.Context(), "old"); err != nil || !restored.CanTakeBack || restored.Changed != 1 {
		t.Errorf("details after undo: %+v err=%v", restored, err)
	}
}

// A payment of an import from before that a later file has too stays with that file.
func TestTakingBackAnEarlierImportLeavesWhatALaterOneHas(t *testing.T) {
	h := newHome(t)
	h.earlier("a", "checking", "old", -5_50)
	h.earlier("b", "checking", "old", -5_50)
	h.left("old", "checking", -5_50, "a", "b")
	h.read("june", "checking", coffee)
	h.add("june")
	h.ok(h.s.TakeBack(t.Context(), "old", ChangedRemove))
	h.want("checking 06-15 BLUE BOTTLE -5.50")
	if d := h.details("june"); d.Counts != (Counts{Lines: 1, New: 1}) || d.Changed != 0 {
		t.Errorf("got %+v", d)
	}
	h.ok(h.s.TakeBack(t.Context(), "june", ChangedRemove))
	h.want()
}
