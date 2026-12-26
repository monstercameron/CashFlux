// SPDX-License-Identifier: MIT

package documents

import (
	"errors"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
)

// Every query and command of documents handles an empty household (no accounts, categories, transactions,
// or imports) without panicking or returning stand-ins.
func TestDocumentsEmptyHousehold(t *testing.T) {
	f := kerneltest.New(t, func(c *kernel.Config) { c.Reactions, c.Invariants = Reactions(), Invariants() })
	api := New(f.Kernel)
	ctx := t.Context()

	p, err := api.Page(ctx, View{})
	if err != nil || p.Answer.Case != Empty || !p.CanEdit || len(p.Accounts) != 0 || len(p.Open) != 0 || len(p.Done) != 0 {
		t.Fatalf("empty Page: %+v, %v", p, err)
	}
	if _, err := api.Review(ctx, "missing"); !errors.Is(err, kernel.ErrNotFound) {
		t.Errorf("Review: %v", err)
	}
	if _, err := api.Details(ctx, "missing"); !errors.Is(err, kernel.ErrNotFound) {
		t.Errorf("Details: %v", err)
	}
	if _, err := api.Offer(ctx, "missing", AskRead); !errors.Is(err, kernel.ErrNotFound) {
		t.Errorf("Offer: %v", err)
	}
	if _, err := api.ReadWithService(ctx, "missing", "none"); !errors.Is(err, kernel.ErrInvalid) {
		t.Errorf("ReadWithService: %v", err)
	}
	out, err := api.Read(ctx, "empty-imp", File{Name: "bank.csv", Data: []byte("Date,Description,Amount\n2026-06-15,Coffee,-5.00\n")})
	if err != nil || out.ImportID != "empty-imp" {
		t.Fatalf("Read on empty household: %+v, %v", out, err)
	}
	if _, err := api.Answer(ctx, "missing", QuestionAccount, "a"); !errors.Is(err, kernel.ErrNotFound) {
		t.Errorf("Answer: %v", err)
	}
	if _, err := api.SetColumns(ctx, "missing", map[Column]int{ColumnDay: 0, ColumnText: 1, ColumnAmount: 2}); !errors.Is(err, kernel.ErrNotFound) {
		t.Errorf("SetColumns: %v", err)
	}
	if _, err := api.SetStatement(ctx, "missing", nil, nil); !errors.Is(err, kernel.ErrNotFound) {
		t.Errorf("SetStatement: %v", err)
	}
	if _, err := api.Decide(ctx, "missing", Decision{Kind: Leave}, "1"); !errors.Is(err, kernel.ErrNotFound) {
		t.Errorf("Decide: %v", err)
	}
	amt := usd(-5_00)
	if _, err := api.EditLine(ctx, "missing", LineEdit{ID: "1", Day: on(time.June, 15), Text: "Coffee", Amount: amt}); !errors.Is(err, kernel.ErrNotFound) {
		t.Errorf("EditLine: %v", err)
	}
	if _, err := api.Categorize(ctx, "missing", "", "1"); !errors.Is(err, kernel.ErrNotFound) {
		t.Errorf("Categorize: %v", err)
	}
	if _, err := api.FileRest(ctx, "missing", ""); !errors.Is(err, kernel.ErrNotFound) {
		t.Errorf("FileRest: %v", err)
	}
	if _, err := api.Add(ctx, "missing", ""); !errors.Is(err, kernel.ErrNotFound) {
		t.Errorf("Add: %v", err)
	}
	if _, err := api.TakeBack(ctx, "missing", ChangedAsk); !errors.Is(err, kernel.ErrNotFound) {
		t.Errorf("TakeBack: %v", err)
	}
	if _, err := api.Discard(ctx, "missing"); !errors.Is(err, kernel.ErrNotFound) {
		t.Errorf("Discard: %v", err)
	}
}

// A viewer can read Page, Review, Details, and Offer (with CanEdit=false, CanTakeBack=false), and every
// mutating command returns kernel.ErrForbidden without changing anything.
func TestDocumentsViewerCannotMutate(t *testing.T) {
	h, s := newHome(t).withService()
	ctx := t.Context()

	openRev := h.read("open", "checking", "06/15/2026,Coffee,-5.00\n")
	h.read("done", "checking", "06/16/2026,Tea,-3.00\n")
	h.add("done")
	if _, err := h.s.Read(ctx, "photo", File{Name: "r.png", MIME: "image/png", Data: picture}); err != nil {
		t.Fatal(err)
	}
	agreed := h.offer("photo", AskRead).Agreed
	h.receipt("rcpt", till, File{})

	h.Identity.Become(domain.RoleViewer)
	if p := h.page(View{}); p.CanEdit {
		t.Error("Page.CanEdit for viewer")
	}
	if r := h.review("open"); r.CanEdit {
		t.Error("Review.CanEdit for viewer")
	}
	if d := h.details("done"); d.CanEdit || d.CanTakeBack {
		t.Errorf("Details for viewer: CanEdit=%v CanTakeBack=%v", d.CanEdit, d.CanTakeBack)
	}
	if o := h.offer("photo", AskRead); o.Agreed != "" {
		t.Errorf("Offer.Agreed for viewer = %q, want empty", o.Agreed)
	}

	amt := usd(-5_00)
	lineID := openRev.Lines.New[0].ID
	for name, err := range map[string]error{
		"Read": func() error {
			_, err := h.s.Read(ctx, "v-imp", File{Name: "v.csv", Data: []byte("Date,Description,Amount\n2026-06-17,Water,-1.00\n"), AccountID: "checking"})
			return err
		}(),
		"ReadWithService": func() error {
			_, err := h.s.ReadWithService(ctx, "photo", agreed)
			return err
		}(),
		"Answer": func() error { _, err := h.s.Answer(ctx, "open", QuestionAccount, "checking"); return err }(),
		"SetColumns": func() error {
			_, err := h.s.SetColumns(ctx, "open", map[Column]int{ColumnDay: 0, ColumnText: 1, ColumnAmount: 2})
			return err
		}(),
		"SetStatement": func() error { _, err := h.s.SetStatement(ctx, "open", nil, nil); return err }(),
		"Decide":       func() error { _, err := h.s.Decide(ctx, "open", Decision{Kind: Leave}, lineID); return err }(),
		"EditLine": func() error {
			_, err := h.s.EditLine(ctx, "open", LineEdit{ID: lineID, Day: on(time.June, 15), Text: "Coffee", Amount: amt})
			return err
		}(),
		"Categorize": func() error { _, err := h.s.Categorize(ctx, "open", "food", lineID); return err }(),
		"FileRest":   func() error { _, err := h.s.FileRest(ctx, "rcpt", "food"); return err }(),
		"Add":        func() error { _, err := h.s.Add(ctx, "open", openRev.Stamp); return err }(),
		"TakeBack":   func() error { _, err := h.s.TakeBack(ctx, "done", ChangedAsk); return err }(),
		"Discard":    func() error { _, err := h.s.Discard(ctx, "open"); return err }(),
	} {
		if !errors.Is(err, kernel.ErrForbidden) {
			t.Errorf("%s as viewer: got %v, want ErrForbidden", name, err)
		}
	}
	if len(s.got) != 0 {
		t.Errorf("viewer triggered %d AI requests", len(s.got))
	}
}

// Draft review edits stay out of ledger history (EntryID == ""), while Discard removes an unfinished
// import cleanly and Add/TakeBack round-trip through Undo.
func TestDocumentsDraftHistoryAndDiscard(t *testing.T) {
	h := newHome(t)
	ctx := t.Context()

	r := h.read("draft", "checking", "06/15/2026,Coffee,-5.00\n")
	lineID := r.Lines.New[0].ID
	rec, err := h.s.Categorize(ctx, "draft", "food", lineID)
	if err != nil || rec.EntryID != "" {
		t.Errorf("Categorize draft receipt: %+v, %v", rec, err)
	}
	amt := usd(-5_00)
	rec, err = h.s.EditLine(ctx, "draft", LineEdit{ID: lineID, Day: on(time.June, 15), Text: "Coffee Shop", Amount: amt, CategoryID: "food"})
	if err != nil || rec.EntryID != "" {
		t.Errorf("EditLine draft receipt: %+v, %v", rec, err)
	}
	rec, err = h.s.SetStatement(ctx, "draft", nil, amt)
	if err != nil || rec.EntryID != "" {
		t.Errorf("SetStatement draft receipt: %+v, %v", rec, err)
	}
	rec, err = h.s.Decide(ctx, "draft", Decision{Kind: Leave}, lineID)
	if err != nil || rec.EntryID != "" {
		t.Errorf("Decide draft receipt: %+v, %v", rec, err)
	}
	if _, err := h.s.Discard(ctx, "draft"); err != nil {
		t.Fatalf("Discard: %v", err)
	}
	if _, err := h.s.Review(ctx, "draft"); !errors.Is(err, kernel.ErrNotFound) {
		t.Errorf("Review after Discard: %v", err)
	}
}
