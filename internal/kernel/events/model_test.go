// SPDX-License-Identifier: MIT

package events_test

import (
	"errors"
	"fmt"
	"math"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/events"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/leanvectors"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/settings"
)

// modelEntry mirrors CashFlux.Events.Entry in formal/lean/CashFlux/EventsRefunds.lean. The rate is what a minor unit
// is worth in cents, and den is 0 without one. offset is the day, counted from today.
type modelEntry struct {
	own                                           int64
	currency                                      string
	num, den                                      int64
	offset                                        int
	taken, other, transfer, leftOut, onlyCorrects bool
}

// modelLink says which entry is money back for which, and the amount that a person typed or 0.
type modelLink struct {
	purchase, refund int
	amount           int64
}

// modelVector holds one row from formal/lean/vectors/events.tsv.
type modelVector struct {
	planned                                                      int64
	entries                                                      []modelEntry
	links                                                        []modelLink
	net, cost, spent, gained, focusAmount, left, remaining, over int64
	otherNet                                                     int64
	incomplete, focusGained, otherIncomplete                     bool
	usedPct, transactions, counted, leftOut, later               int
}

// fieldReader takes the fields of a row one after the other.
type fieldReader struct {
	t      *testing.T
	fields []string
}

func (r *fieldReader) text() string {
	r.t.Helper()
	if len(r.fields) == 0 {
		r.t.Fatal("a row of events.tsv has too few fields")
	}
	next := r.fields[0]
	r.fields = r.fields[1:]
	return next
}

func (r *fieldReader) number() int64 {
	r.t.Helper()
	text := r.text()
	v, err := strconv.ParseInt(text, 10, 64)
	if err != nil {
		r.t.Fatalf("parse int %q: %v", text, err)
	}
	return v
}

func (r *fieldReader) yes() bool {
	r.t.Helper()
	v := r.number()
	if v != 0 && v != 1 {
		r.t.Fatalf("parse bool %d", v)
	}
	return v == 1
}

// parts reads a list, one reader for each of its items.
func (r *fieldReader) parts() []*fieldReader {
	text := r.text()
	if text == "" {
		return nil
	}
	var out []*fieldReader
	for item := range strings.SplitSeq(text, ",") {
		out = append(out, &fieldReader{r.t, strings.Split(item, ":")})
	}
	return out
}

func (r *fieldReader) end() {
	r.t.Helper()
	if len(r.fields) != 0 {
		r.t.Fatalf("a row of events.tsv has fields that nobody reads: %q", r.fields)
	}
}

func parseVector(t *testing.T, line string) modelVector {
	t.Helper()
	r := &fieldReader{t, strings.Split(line, "\t")}
	v := modelVector{planned: r.number()}
	for _, e := range r.parts() {
		v.entries = append(v.entries, modelEntry{own: e.number(), currency: e.text(), num: e.number(), den: e.number(), offset: int(e.number()),
			taken: e.yes(), other: e.yes(), transfer: e.yes(), leftOut: e.yes(), onlyCorrects: e.yes()})
		e.end()
	}
	for _, l := range r.parts() {
		v.links = append(v.links, modelLink{purchase: int(l.number()), refund: int(l.number()), amount: l.number()})
		l.end()
	}
	v.net, v.cost, v.spent, v.gained = r.number(), r.number(), r.number(), r.number()
	v.incomplete, v.focusGained, v.focusAmount = r.yes(), r.yes(), r.number()
	v.left, v.remaining, v.over, v.usedPct = r.number(), r.number(), r.number(), int(r.number())
	v.transactions, v.counted, v.leftOut, v.later = int(r.number()), int(r.number()), int(r.number()), int(r.number())
	v.otherNet, v.otherIncomplete = r.number(), r.yes()
	r.end()
	return v
}

// modelBooks is a household with the entries of a row and two events that have some of them.
type modelBooks struct {
	f            *kerneltest.Fixture
	api          events.API
	ids          []string
	taken, other []string
}

// seedRates gives the household the exchange rates of a row.
func (b *modelBooks) seedRates(t *testing.T, v modelVector) {
	t.Helper()
	known := settings.Settings{BaseCurrency: "USD", FXRates: map[string]money.Rate{}}
	var units currency.Units
	for _, e := range v.entries {
		if e.currency == "USD" || e.den == 0 {
			continue
		}
		rate, err := money.NewRate(e.num*units.Whole(e.currency), e.den*units.Whole("USD"))
		if err != nil {
			t.Fatal(err)
		}
		known.FXRates[e.currency] = rate
	}
	if _, err := b.f.Do(t.Context(), kernel.Command{Name: "test.rates", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
		return kernel.PutSettings(tx, known)
	}}); err != nil {
		t.Fatal(err)
	}
}

// seedEntry books entry i of a row. Every third purchase is split, another one in the next row: that changes no figure.
// Corrections are of both kinds.
func (b *modelBooks) seedEntry(t *testing.T, row, i int, e modelEntry) {
	t.Helper()
	id := fmt.Sprintf("t%02d", i)
	if e.onlyCorrects && !e.leftOut && !e.transfer && i%2 == 1 {
		id = domain.AdjustmentPrefix + id
	}
	tx := domain.Transaction{ID: id, AccountID: e.currency, Date: day(18 + e.offset), Amount: money.New(e.own, e.currency), ExcludeFromReports: e.leftOut}
	if e.onlyCorrects && !tx.CorrectsBalance() {
		tx.BalanceCheckpointAt = tx.Date
	}
	if e.transfer {
		peer := tx
		tx.TransferAccountID, tx.TransferGroupID = e.currency+"-save", id
		peer.ID, peer.AccountID, peer.TransferAccountID, peer.TransferGroupID = id+"-peer", tx.TransferAccountID, tx.AccountID, id
		peer.Amount = money.New(-e.own, e.currency)
		kerneltest.Seed(t, b.f, kernel.Transactions, peer)
	} else if (row+i)%3 == 0 && e.own <= -3 && !e.onlyCorrects {
		tx.Splits = []domain.CategorySplit{
			{CategoryID: "food", Amount: money.New(e.own/3, e.currency)},
			{CategoryID: "fun", Amount: money.New(e.own-e.own/3, e.currency)},
		}
	}
	kerneltest.Seed(t, b.f, kernel.Transactions, tx)
	b.ids = append(b.ids, id)
	if e.taken {
		b.taken = append(b.taken, id)
		kerneltest.Seed(t, b.f, kernel.TxnLinks, domain.EventLink("ev", id, kerneltest.Now))
	} else {
		kerneltest.Seed(t, b.f, kernel.TxnLinks, domain.NotInEventLink("ev", id, kerneltest.Now))
	}
	if e.other {
		b.other = append(b.other, id)
		kerneltest.Seed(t, b.f, kernel.TxnLinks, domain.EventLink("other", id, kerneltest.Now))
	}
}

func seedModel(t *testing.T, at int, v modelVector) *modelBooks {
	t.Helper()
	b := &modelBooks{f: kerneltest.New(t)}
	for _, code := range []string{"USD", "EUR", "JPY", "KWD", "CHF"} {
		kerneltest.Seed(t, b.f, kernel.Accounts, domain.Account{ID: code, Name: code, Currency: code},
			domain.Account{ID: code + "-save", Name: code + " savings", Currency: code})
	}
	kerneltest.Seed(t, b.f, kernel.Categories, domain.Category{ID: "food", Name: "Food", Kind: domain.KindExpense},
		domain.Category{ID: "fun", Name: "Fun", Kind: domain.KindExpense})
	b.seedRates(t, v)
	plan := money.New(v.planned, "USD")
	// The first event is the one at the top of the page: it goes on today.
	kerneltest.Seed(t, b.f, kernel.Events,
		domain.Event{ID: "ev", Name: "Model Event", Start: day(1), End: day(20), Planned: &plan},
		domain.Event{ID: "other", Name: "Other Event", Start: day(1), End: day(2)})
	for i, e := range v.entries {
		b.seedEntry(t, at, i, e)
	}
	for i, l := range v.links {
		link := domain.RefundLink(b.ids[l.purchase], b.ids[l.refund], kerneltest.Now.Add(time.Duration(i)*time.Minute))
		if l.amount != 0 {
			link.Amount = money.New(l.amount, v.entries[l.purchase].currency)
		}
		kerneltest.Seed(t, b.f, kernel.TxnLinks, link)
	}
	b.api = events.New(b.f.Kernel)
	return b
}

func is(total kernel.Total, amount int64, incomplete bool) bool {
	return total.Amount == money.New(amount, "USD") && total.Complete() != incomplete
}

// verifyAgainstKernel puts the entries of row n into a real household and compares Page, Choosing, Course and Cost with
// what the proved model says.
func verifyAgainstKernel(t *testing.T, n int, v modelVector) {
	t.Helper()
	b := seedModel(t, n, v)
	p := page(t, b.api)
	at := slices.IndexFunc(p.Events, func(r events.Row) bool { return r.ID == "ev" })
	row, other := p.Events[at], p.Events[1-at]
	if !is(row.Net, v.net, v.incomplete) || row.Left == nil || !is(*row.Left, v.left, v.incomplete) || row.Used != v.usedPct {
		t.Errorf("Page: net %+v, left %+v, used %d; want %+v", row.Net, row.Left, row.Used, v)
	}
	if row.Transactions != v.transactions || row.LeftOut != v.leftOut || row.Later != v.later {
		t.Errorf("Page: %d transactions, %d left out, %d later; want %d, %d, %d", row.Transactions, row.LeftOut, row.Later, v.transactions, v.leftOut, v.later)
	}
	if !is(other.Net, v.otherNet, v.otherIncomplete) {
		t.Errorf("Page: net of the other event %+v, want %d, incomplete %v", other.Net, v.otherNet, v.otherIncomplete)
	}
	if p.Focus == nil || p.Focus.ID != "ev" || p.Focus.Gained != v.focusGained || !is(p.Focus.Amount, v.focusAmount, v.incomplete) {
		t.Errorf("Page: focus %+v, want gained=%v amount=%d", p.Focus, v.focusGained, v.focusAmount)
	}
	if ch := choosing(t, b.api, "ev"); !reflect.DeepEqual(ch.Event, withoutProposed(row, ch.Event)) {
		t.Errorf("Choosing: %+v, want the row of Page %+v", ch.Event, row)
	}
	verifyCourse(t, course(t, b.api, "ev"), v)
	for _, ask := range []struct {
		ids        []string
		net        int64
		incomplete bool
	}{{b.taken, v.net, v.incomplete}, {b.other, v.otherNet, v.otherIncomplete}} {
		if got, err := b.api.Cost(t.Context(), ask.ids); err != nil || !is(got, ask.net, ask.incomplete) {
			t.Errorf("Cost of %v: %+v, %v; want %d, incomplete %v", ask.ids, got, err, ask.net, ask.incomplete)
		}
	}
}

// withoutProposed is row with the proposals of the same event elsewhere: those are not in the model.
func withoutProposed(row, elsewhere events.Row) events.Row {
	row.Proposed = elsewhere.Proposed
	return row
}

// verifyCourse checks that the days add up to the cost and that what counts, and nothing else, is on them.
func verifyCourse(t *testing.T, c events.Course, v modelVector) {
	t.Helper()
	var sum int64
	payments := 0
	for _, d := range c.Days {
		sum += d.Cost.Amount.Amount
		payments += d.Payments
	}
	last := c.Days[len(c.Days)-1]
	if sum != v.cost || !is(last.Total, v.cost, v.incomplete) || payments != v.counted {
		t.Errorf("Course: the days cost %d, the last total is %+v, with %d payments; want %d, incomplete %v, %d", sum, last.Total, payments, v.cost, v.incomplete, v.counted)
	}
}

// TestLeanEventsParity checks every committed row of formal/lean/vectors/events.tsv
// against internal/kernel/events (Page, Choosing, Course, Cost).
func TestLeanEventsParity(t *testing.T) {
	lines := leanvectors.Lines(t, "events.tsv")
	if len(lines) < 400 {
		t.Fatalf("events.tsv has only %d lines, want >= 400", len(lines))
	}
	for i, line := range lines {
		v := parseVector(t, line)
		if v.cost+v.left != v.planned || v.remaining-v.over != v.left || v.spent-v.gained != v.cost || v.focusAmount < 0 {
			t.Fatalf("events.tsv line %d violated model invariants: %+v", i+1, v)
		}
		if verifyAgainstKernel(t, i, v); t.Failed() {
			t.Fatalf("events.tsv line %d: %s", i+1, line)
		}
	}
}

// TestMonotonicityExpensesAndRefunds verifies Lean theorems add_expense_mono, add_refund_mono,
// and refund_cancels_expense directly on internal/kernel/events.
func TestMonotonicityExpensesAndRefunds(t *testing.T) {
	f, api := household(t)
	draft := trip()
	draft.Planned = planned(4000, "USD")
	if _, err := api.Add(t.Context(), draft); err != nil {
		t.Fatal(err)
	}
	base := page(t, api).Events[0]
	baseCost := -base.Net.Amount.Amount

	// Add a linked expense: cost/used/over never decrease, left/remaining never increase.
	kerneltest.Seed(t, f, kernel.Transactions, spend("extra", 7, 1500, "USD"))
	if _, err := api.SetTagged(t.Context(), "trip", "extra", true); err != nil {
		t.Fatal(err)
	}
	afterExp := page(t, api).Events[0]
	expCost := -afterExp.Net.Amount.Amount
	if expCost < baseCost || max(expCost, 0) < max(baseCost, 0) || afterExp.Left.Amount.Amount > base.Left.Amount.Amount || afterExp.Used < base.Used {
		t.Fatalf("expense broke monotonicity: base=%+v afterExp=%+v", base, afterExp)
	}

	// Add a matching linked refund: cancels the expense and restores exact base figures.
	kerneltest.Seed(t, f, kernel.Transactions, spend("extra-refund", 8, -1500, "USD"))
	if _, err := api.SetTagged(t.Context(), "trip", "extra-refund", true); err != nil {
		t.Fatal(err)
	}
	afterMatch := page(t, api).Events[0]
	if afterMatch.Net.Amount != base.Net.Amount || afterMatch.Left.Amount != base.Left.Amount || afterMatch.Used != base.Used {
		t.Fatalf("matching refund did not cancel expense: base=%+v afterMatch=%+v", base, afterMatch)
	}

	// Add a large linked refund exceeding all expenses: spent clamps to 0, Used clamps to 0, Left grows.
	kerneltest.Seed(t, f, kernel.Transactions, spend("big-refund", 9, -8000, "USD"))
	if _, err := api.SetTagged(t.Context(), "trip", "big-refund", true); err != nil {
		t.Fatal(err)
	}
	afterBig := page(t, api).Events[0]
	bigCost := -afterBig.Net.Amount.Amount
	if bigCost > baseCost || max(bigCost, 0) != 0 || afterBig.Left.Amount.Amount < base.Left.Amount.Amount || afterBig.Used != 0 {
		t.Fatalf("large refund broke monotonicity: base=%+v afterBig=%+v", base, afterBig)
	}
}

// TestRestSubOverflowReturnsError verifies that overflowing whole.Sub(cost.Amount) in plan.go
// returns money.ErrOverflow cleanly instead of silently wrapping.
func TestRestSubOverflowReturnsError(t *testing.T) {
	f, api := household(t)
	kerneltest.Seed(t, f, kernel.Transactions,
		domain.Transaction{ID: "huge-refund", AccountID: "USD", Date: day(18), Amount: money.New(math.MaxInt64, "USD")})
	draft := events.Draft{ID: "huge-gain", Name: "Huge Gain", FirstDay: day(18), LastDay: day(18), Planned: planned(1000, "USD")}
	if _, err := api.Add(t.Context(), draft); err != nil {
		t.Fatal(err)
	}
	if _, err := api.Page(t.Context()); !errors.Is(err, money.ErrOverflow) {
		t.Errorf("Page: got %v, want ErrOverflow", err)
	}
	if _, err := api.Choosing(t.Context(), "huge-gain"); !errors.Is(err, money.ErrOverflow) {
		t.Errorf("Choosing: got %v, want ErrOverflow", err)
	}
}
