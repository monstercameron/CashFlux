// SPDX-License-Identifier: MIT

package documents

import (
	"errors"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/money"
)

func (h home) page(view View) Page {
	h.Helper()
	p, err := h.s.Page(h.Context(), view)
	if err != nil {
		h.Fatal(err)
	}
	return p
}

// with reads and adds a file that has no open questions.
func (h home) with(id, account, text string) {
	h.Helper()
	h.read(id, account, text)
	h.add(id)
}

func TestTheAnswerOfThePage(t *testing.T) {
	h := newHome(t)
	if p := h.page(View{}); p.Answer.Case != Empty || !p.CanEdit || len(p.Accounts) != 3 || p.Limits.Files == 0 || !p.Today.Equal(on(time.July, 1)) {
		t.Fatalf("got %+v", p)
	}
	h.read("june", "checking", june)
	if a := h.page(View{}).Answer; a.Case != Waiting || a.Count != 1 || a.File != "june.csv" || a.Account != "Checking" || a.Lines != 4 || a.Need != 0 {
		t.Errorf("got %+v", a)
	}
	h.read("card", "card", "06/13/2026,SHOP,-5.00\n")
	if a := h.page(View{}).Answer; a.Case != Waiting || a.Count != 2 || a.File != "" {
		t.Errorf("got %+v", a)
	}
	h.add("june")
	h.ok(h.s.Discard(t.Context(), "card"))
	if a := h.page(View{}).Answer; a.Case != Current || a.Account != "Checking" || !a.Through.Equal(on(time.June, 30)) {
		t.Errorf("got %+v", a)
	}
	h.with("card", "card", "06/13/2026,SHOP,-5.00\n")
	if a := h.page(View{}).Answer; a.Case != Behind || a.AccountID != "card" || !a.Through.Equal(on(time.June, 13)) || !a.Others.Equal(on(time.June, 30)) {
		t.Errorf("got %+v", a)
	}
	h.with("card2", "card", "06/20/2026,SHOP,-6.00\n")
	if a := h.page(View{}).Answer; a.Case != Current || a.Count != 2 || a.Account != "" || !a.Through.Equal(on(time.June, 20)) {
		t.Errorf("got %+v", a)
	}
	// Later nobody has imported for long, and the old files are still what is known.
	h.Clock.Set(on(time.July, 1).AddDate(2, 0, 0))
	if a := h.page(View{}).Answer; a.Case != Current || a.Count != 2 {
		t.Errorf("got %+v", a)
	}
}

func TestTheListOfImports(t *testing.T) {
	h := newHome(t)
	h.with("june", "checking", june)
	h.Clock.Set(on(time.July, 2))
	h.with("card", "card", "06/13/2026,SHOP,-5.00\n")
	h.read("open", "savings", "06/13/2026,GIFT,5.00\n")
	p := h.page(View{})
	if len(p.Open) != 1 || p.Open[0].ID != "open" || p.DoneCount != 2 || p.Done[0].ID != "card" || p.Done[1].Counts.New != 4 ||
		!p.Done[1].From.Equal(on(time.June, 15)) || !p.Done[1].To.Equal(on(time.June, 30)) {
		t.Fatalf("got %+v, %+v", p.Open, p.Done)
	}
	if p = h.page(View{Done: 1}); len(p.Done) != 1 || p.DoneCount != 2 {
		t.Errorf("got %+v", p.Done)
	}
	if p = h.page(View{Search: "JUNE"}); len(p.Done) != 1 || len(p.Open) != 0 || p.Answer.Case != Waiting {
		t.Errorf("got %+v", p)
	}
	if p = h.page(View{AccountID: "savings"}); len(p.Done) != 0 || len(p.Open) != 1 {
		t.Errorf("got %+v", p)
	}
	h.Identity.Become(domain.RoleViewer)
	if p = h.page(View{}); p.CanEdit {
		t.Error("a viewer may not edit")
	}
	if _, err := h.s.TakeBack(t.Context(), "june", ChangedAsk); !errors.Is(err, kernel.ErrForbidden) {
		t.Errorf("got %v", err)
	}
	if d := h.details("june"); d.CanEdit || d.CanTakeBack {
		t.Error("a viewer cannot take back")
	}
}

// Regression test for #857: both Open and Done lists place newer imports first
// even when the newer import has a lexicographically larger ID.
func TestImportsListPlacesNewestFirstRegardlessOfID(t *testing.T) {
	h := newHome(t)
	h.with("alpha", "checking", june)
	h.read("a-open", "savings", "06/13/2026,GIFT,5.00\n")
	h.Clock.Set(on(time.July, 2))
	h.with("zeta", "card", "06/13/2026,SHOP,-5.00\n")
	h.read("z-open", "savings", "06/14/2026,GIFT,6.00\n")
	p := h.page(View{})
	if len(p.Done) != 2 || p.Done[0].ID != "zeta" || p.Done[1].ID != "alpha" {
		t.Fatalf("Done order = %+v, want [zeta alpha]", p.Done)
	}
	if len(p.Open) != 2 || p.Open[0].ID != "z-open" || p.Open[1].ID != "a-open" {
		t.Fatalf("Open order = %+v, want [z-open a-open]", p.Open)
	}
}

func usd(minor int64) *money.Money { m := money.New(minor, "USD"); return &m }

func TestTheLinesAreComparedWithTheStatement(t *testing.T) {
	h := newHome(t)
	h.read("june", "checking", june)
	_, err := h.s.SetStatement(t.Context(), "june", usd(100_00), &money.Money{Amount: 1, Currency: "EUR"})
	refused(t, err, ProblemCurrency)
	h.ok(h.s.SetStatement(t.Context(), "june", usd(1000_00), nil))
	if c := h.review("june").Check; c.Start.Amount != 1000_00 || c.End != nil || c.Off != nil {
		t.Errorf("got %+v", c)
	}
	h.ok(h.s.SetStatement(t.Context(), "june", usd(1000_00), usd(2101_40)))
	if r := h.review("june"); r.Off == nil || r.Off.Amount != -12_40 {
		t.Fatalf("got %+v", r.Off)
	}
	h.add("june")
	h.read("july", "checking", "07/13/2026,GYM,-30.00\n")
	h.ok(h.s.SetStatement(t.Context(), "july", usd(2000_00), usd(1960_00)))
	h.add("july")
	p := h.page(View{})
	if len(p.Concerns) != 3 {
		t.Fatalf("got %+v", p.Concerns)
	}
	want := map[ConcernKind]int64{ConcernShort: 12_40, ConcernOver: 10_00, ConcernGap: -101_40}
	for _, c := range p.Concerns {
		if c.Amount.Amount != want[c.Kind] || c.Name != "Checking" {
			t.Errorf("got %+v", c)
		}
	}
	if d := h.details("june"); d.Off.Amount != -12_40 || d.Check.End.Amount != 2101_40 {
		t.Errorf("got %+v", d.Check)
	}
	// What was taken back is no concern.
	h.ok(h.s.TakeBack(t.Context(), "june", ChangedAsk))
	if p = h.page(View{}); len(p.Concerns) != 1 || p.Concerns[0].Kind != ConcernOver {
		t.Errorf("got %+v", p.Concerns)
	}
}

func TestABalanceBesideTheLines(t *testing.T) {
	for name, tc := range map[string]struct {
		account, text string
		start, end    int64
		line          int
	}{
		"oldest first": {"checking", "06/01/2026,A,-10.00,90.00\n06/02/2026,B,5.00,95.00\n", 100_00, 95_00, 0},
		"newest first": {"checking", "06/02/2026,B,5.00,95.00\n06/01/2026,A,-10.00,90.00\n", 100_00, 95_00, 0},
		"what is owed": {"card", "06/01/2026,A,-10.00,110.00\n06/02/2026,B,5.00,105.00\n", 100_00, 105_00, 0},
		"a line lost":  {"checking", "06/01/2026,A,-10.00,90.00\n06/03/2026,B,5.00,80.00\n06/04/2026,C,1.00,81.00\n", 100_00, 81_00, 3},
	} {
		h := newHome(t)
		if _, err := h.s.Read(t.Context(), "file", File{Name: "file.csv", AccountID: tc.account, Data: []byte("Date,Description,Amount,Balance\n" + tc.text)}); err != nil {
			t.Fatal(err)
		}
		c := h.review("file").Check
		if c == nil || c.Start.Amount != tc.start || c.End.Amount != tc.end || c.Line != tc.line || c.Off.IsZero() != (tc.line == 0) {
			t.Errorf("%s: got %+v", name, c)
		}
	}
}

func TestImportsFromBefore(t *testing.T) {
	h := newHome(t)
	kerneltest.Seed(t, h.Fixture, kernel.Documents,
		domain.Document{ID: "old", Filename: "march.csv", UploadedAt: on(time.April, 1), AccountID: "checking", RowCount: 1, DuplicateCount: 2, RowsLinked: true},
		domain.Document{ID: "older", Filename: "photo.jpg", Kind: domain.DocImage, UploadedAt: on(time.March, 1), RowCount: 3, SkippedCount: 1})
	h.change("t", func(x *domain.Transaction) {
		x.AccountID, x.Date, x.Desc, x.Amount, x.SourceDocID = "checking", on(time.March, 3), "RENT", money.New(-900_00, "USD"), "old"
	})
	p := h.page(View{})
	if p.Answer.Case != Unknown || p.Answer.Count != 2 || p.DoneCount != 2 || p.Done[0].Counts != (Counts{Lines: 3, New: 1, Here: 2}) || p.Done[1].Kind != Receipt {
		t.Fatalf("got %+v, %+v", p.Answer, p.Done)
	}
	d, err := h.s.Details(t.Context(), "older")
	if err != nil || !d.NoLines || d.CanTakeBack {
		t.Errorf("got %+v, %v", d, err)
	}
	_, err = h.s.TakeBack(t.Context(), "older", ChangedAsk)
	refused(t, err, ProblemOld)
	h.ok(h.s.TakeBack(t.Context(), "old", ChangedAsk))
	h.want()
	if p = h.page(View{Search: "march"}); !p.Done[0].TakenBack {
		t.Errorf("got %+v", p.Done)
	}
	for _, err := range []error{
		func() error { _, err := h.s.Details(t.Context(), "none"); return err }(),
		func() error { _, err := h.s.Review(t.Context(), "none"); return err }(),
		func() error { _, err := h.s.Review(t.Context(), "old"); return err }(),
		func() error { _, err := h.s.TakeBack(t.Context(), "none", ChangedAsk); return err }(),
	} {
		if !errors.Is(err, kernel.ErrNotFound) {
			t.Errorf("got %v", err)
		}
	}
}
