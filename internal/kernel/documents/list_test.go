// SPDX-License-Identifier: MIT

package documents

import (
	"slices"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/money"
)

// says fails unless a row names a shop and a total in US cents, or neither.
func says(t *testing.T, row Row, shop string, total int64) {
	t.Helper()
	if row.Shop != shop || (row.Total == nil) != (total == 0) || row.Total != nil && *row.Total != money.New(total, "USD") {
		t.Errorf("%s: got %q and %+v, want %q and %d", row.ID, row.Shop, row.Total, shop, total)
	}
}

func rowOf(t *testing.T, p Page, id string) Row {
	t.Helper()
	rows := slices.Concat(p.Open, p.Done)
	at := slices.IndexFunc(rows, func(r Row) bool { return r.ID == id })
	if at < 0 {
		t.Fatalf("there is no row %q in %+v", id, rows)
	}
	return rows[at]
}

func TestARowSaysTheOnePayment(t *testing.T) {
	h := newHome(t)
	h.typed("payment", on(time.June, 16), "SQ *CORNER", -4_50)
	h.receipt("till", till, File{})
	h.with("one", "card", "06/13/2026,SHOP,-5.00\n")
	h.with("many", "checking", june)
	h.with("again", "checking", june+"06/28/2026,REFUND,7.00\n")
	h.read("open", "savings", "06/13/2026,GIFT,5.00\n")
	p := h.page(View{})
	says(t, rowOf(t, p, "till"), "CORNER MARKET", 4_50) // before it is added
	says(t, rowOf(t, p, "one"), "SHOP", 5_00)
	says(t, rowOf(t, p, "many"), "", 0)
	says(t, rowOf(t, p, "again"), "REFUND", -7_00) // the rest was there
	says(t, rowOf(t, p, "open"), "", 0)            // nothing was brought in yet
	h.ok(h.s.TakeBack(t.Context(), "one", ChangedAsk))
	says(t, rowOf(t, h.page(View{}), "one"), "SHOP", 5_00)
	says(t, h.details("again").Row, "REFUND", -7_00)
}

func TestTheKindsOfImports(t *testing.T) {
	h := newHome(t)
	if p := h.page(View{}); len(p.Kinds)+len(p.Reaches) != 0 || !p.Answer.Last.IsZero() {
		t.Errorf("got %v, %v and %v", p.Kinds, p.Reaches, p.Answer.Last)
	}
	h.with("june", "checking", june)
	h.receipt("till", till, File{})
	for kind, want := range map[Kind][]string{"": {"till", "june"}, Statement: {"june"}, Receipt: {"till"}, Orders: nil} {
		p := h.page(View{Kind: kind})
		var got []string
		for _, r := range slices.Concat(p.Open, p.Done) {
			got = append(got, r.ID)
		}
		if !slices.Equal(got, want) || !slices.Equal(p.Kinds, []Kind{Statement, Receipt}) || p.DoneCount != len(p.Done) {
			t.Errorf("%q: got %v of %v", kind, got, p.Kinds)
		}
	}
}

func TestHowFarTheFilesGo(t *testing.T) {
	h := newHome(t)
	h.with("june", "checking", june)
	h.Clock.Set(on(time.July, 3).Add(time.Hour))
	h.with("card", "card", "06/13/2026,SHOP,-5.00\n")
	h.read("open", "savings", "06/13/2026,GIFT,5.00\n") // does not count, and hides neither
	p := h.page(View{AccountID: "savings"})
	want := []Reach{{"card", "Card", on(time.June, 13), true}, {"checking", "Checking", on(time.June, 30), false}}
	if !slices.Equal(p.Reaches, want) || p.Answer.Case != Waiting || !p.Answer.Last.Equal(on(time.July, 3)) {
		t.Errorf("got %+v and %+v", p.Reaches, p.Answer)
	}
	h.with("card2", "card", "06/20/2026,SHOP,-6.00\n")
	if p = h.page(View{}); p.Reaches[0].Behind || !p.Reaches[0].Through.Equal(on(time.June, 20)) {
		t.Errorf("got %+v", p.Reaches)
	}
	h.ok(h.s.TakeBack(t.Context(), "card2", ChangedAsk))
	h.ok(h.s.TakeBack(t.Context(), "card", ChangedAsk))
	if p = h.page(View{}); len(p.Reaches) != 1 || !p.Answer.Last.Equal(on(time.July, 1)) {
		t.Errorf("got %+v and %v", p.Reaches, p.Answer.Last)
	}
}

func TestWhatImportsFromBeforeStillSay(t *testing.T) {
	h := newHome(t)
	line := func(day, text, amount string) domain.DocumentRow {
		return domain.DocumentRow{Date: day, Description: text, Amount: amount}
	}
	file, photo := domain.DocCSV, domain.DocImage
	kerneltest.Seed(t, h.Fixture, kernel.Documents,
		domain.Document{ID: "booked", Kind: photo, AccountID: "card", UploadedAt: on(time.March, 5), Status: domain.DocExtracted, RowsLinked: true, RowCount: 1,
			Extracted: []domain.DocumentRow{line("2026-03-02", "Nobu, for two", "-240.00")}},
		domain.Document{ID: "uncounted", Kind: photo, AccountID: "card", UploadedAt: on(time.March, 6), Status: domain.DocExtracted},
		domain.Document{ID: "read", Kind: photo, UploadedAt: on(time.March, 7), Status: domain.DocExtracted,
			Extracted: []domain.DocumentRow{line("2026-03-06", "Pharmacy", "-48.20")}},
		domain.Document{ID: "torn", Kind: photo, UploadedAt: on(time.March, 7), Status: domain.DocExtracted,
			Extracted: []domain.DocumentRow{line("soon", "Diner", "a lot")}},
		domain.Document{ID: "lines", Kind: file, AccountID: "checking", UploadedAt: on(time.March, 8), Status: domain.DocImported,
			Extracted: []domain.DocumentRow{line("2026-03-07", "Rent", "-900.00"), line("2026-03-01", "Pay", "900.00")}},
		domain.Document{ID: "there", Kind: file, AccountID: "checking", UploadedAt: on(time.March, 9), Status: domain.DocImported, SkippedCount: 1,
			Extracted: []domain.DocumentRow{line("2026-03-07", "Rent", "-900.00")}},
		domain.Document{ID: "bare", Kind: file, AccountID: "checking", UploadedAt: on(time.March, 10).Add(9 * time.Hour), Status: domain.DocImported, RowCount: 3})
	book := func(id, document, payee string, day time.Time) {
		h.change(id, func(x *domain.Transaction) {
			x.AccountID, x.Date, x.Payee, x.Desc, x.Amount, x.SourceDocID = "card", day, payee, "Dinner", money.New(-240_00, "USD"), document
		})
	}
	book("a", "booked", "Nobu", on(time.March, 3))
	book("b", "uncounted", "", on(time.March, 4))
	book("c", "", "", on(time.March, 4))
	p := h.page(View{})
	march := func(day int) time.Time { return on(time.March, day) }
	for id, want := range map[string]struct {
		shop     string
		total    int64
		from, to time.Time
		added    int
	}{
		"booked":    {"Nobu", 240_00, march(2), march(3), 1},
		"uncounted": {"Dinner", 240_00, march(4), march(4), 1},
		"read":      {"Pharmacy", 48_20, march(6), march(6), 0},
		"torn":      {"Diner", 0, time.Time{}, time.Time{}, 0},
		"lines":     {"", 0, march(1), march(7), 2},
		"there":     {"", 0, march(7), march(7), 0},
		"bare":      {"", 0, time.Time{}, time.Time{}, 3},
	} {
		row := rowOf(t, p, id)
		says(t, row, want.shop, want.total)
		if !row.From.Equal(want.from) || !row.To.Equal(want.to) || row.Counts.New != want.added || row.Counts.Lines != row.Counts.New+row.Counts.Left {
			t.Errorf("%s: got %v to %v with %+v", id, row.From, row.To, row.Counts)
		}
	}
	if !p.Answer.Last.Equal(march(10)) {
		t.Errorf("got %v", p.Answer.Last)
	}
	// It still says so after it was taken back.
	h.ok(h.s.TakeBack(t.Context(), "booked", ChangedAsk))
	row := rowOf(t, h.page(View{}), "booked")
	if says(t, row, "Nobu", 240_00); !row.TakenBack || !row.From.Equal(march(2)) || !row.To.Equal(march(3)) {
		t.Errorf("got %+v", row)
	}
	d, err := h.s.Details(t.Context(), "booked")
	if err != nil {
		t.Fatal(err)
	}
	says(t, d.Row, "Nobu", 240_00)
}

// The list does not call an import ready while its review still asks something about the file.
func TestTheListSaysWhenTheFileIsAskedAbout(t *testing.T) {
	h := newHome(t)
	asks := func(id string, want bool) {
		t.Helper()
		p, r := h.page(View{}), h.review(id)
		if len(p.Open) != 1 || p.Open[0].Asks != want || p.Answer.Asks != want || r.Asks != want {
			t.Errorf("%s: got %+v and %+v, want %v", id, p.Answer, p.Open, want)
		}
		if _, err := h.s.Add(t.Context(), id, r.Stamp); want {
			refused(t, err, ProblemOpen)
		} else if err != nil {
			t.Errorf("%s: %v", id, err)
		}
	}
	h.read("june", "", "06/13/2026,SHOP,-5.00\n06/14/2026,CAFE,-3.00\n")
	if a := h.page(View{}).Answer; a.Need != 0 || a.Account != "" {
		t.Errorf("no single line is open: %+v", a)
	}
	asks("june", true)
	h.ok(h.s.Answer(t.Context(), "june", QuestionAccount, "checking"))
	asks("june", false)

	h.receipt("odd", "When,Who,Plus,Minus,Note\n06/15/2026,SHOP,,6.00,x\n", File{Name: "odd.csv", AccountID: "savings"})
	asks("odd", true)
	h.ok(h.s.SetColumns(t.Context(), "odd", map[Column]int{ColumnDay: 0, ColumnText: 1, ColumnIn: 2, ColumnOut: 3}))
	asks("odd", false)

	// With two of them each row says it for itself.
	h.read("one", "", "06/16/2026,SHOP,-7.00\n")
	h.read("two", "checking", "06/17/2026,SHOP,-8.00\n")
	if p := h.page(View{}); p.Answer.Asks || len(p.Open) != 2 || p.Open[0].Asks == p.Open[1].Asks {
		t.Errorf("got %+v and %+v", p.Answer, p.Open)
	}
}
