// SPDX-License-Identifier: MIT

package documents

import (
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/importtrail"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/kernelread"
	"github.com/monstercameron/CashFlux/internal/kernelread/aidesk"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/settings"
)

func on(month time.Month, d int) time.Time { return time.Date(2026, month, d, 0, 0, 0, 0, time.UTC) }

func account(id, name string, kind domain.AccountType, opening int64) domain.Account {
	a := domain.Account{
		ID: id, Name: name, Type: kind, Class: domain.ClassAsset, OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared,
		Currency: "USD", OpeningBalance: money.New(opening, "USD"),
	}
	if kind == domain.TypeCreditCard {
		a.Class, a.LiabilitySign = domain.ClassLiability, domain.LiabilityNegativeOwed
	}
	return a
}

// home is a household with a checking account, savings and a card, in July 2026.
type home struct {
	*testing.T
	*kerneltest.Fixture
	s service
}

func newHome(t *testing.T) home {
	t.Helper()
	f := kerneltest.New(t, func(c *kernel.Config) { c.Reactions, c.Invariants = Reactions(), Invariants() })
	f.Clock.Set(on(time.July, 1).Add(10 * time.Hour))
	kerneltest.Seed(t, f, kernel.Accounts, account("checking", "Checking", domain.TypeChecking, 1000_00),
		account("savings", "Savings", domain.TypeSavings, 0), account("card", "Card", domain.TypeCreditCard, 0))
	kerneltest.Seed(t, f, kernel.Categories, domain.Category{ID: "food", Name: "Food", Kind: domain.KindExpense},
		domain.Category{ID: "home", Name: "Home", Kind: domain.KindExpense})
	f.Store.Write(t, "settings", "app", settings.Settings{BaseCurrency: "USD"})
	return home{t, f, newService(f.Kernel, aidesk.New(f.Kernel, nil))}
}

func (h home) ok(_ kernel.Receipt, err error) {
	h.Helper()
	if err != nil {
		h.Fatal(err)
	}
}

func (h home) read(id, account, text string) Review {
	h.Helper()
	out, err := h.s.Read(h.Context(), id, File{Name: id + ".csv", Data: []byte("Date,Description,Amount\n" + text), AccountID: account})
	if err != nil {
		h.Fatal(err)
	}
	if out.ImportID != id || !out.Known.IsZero() {
		h.Fatalf("%s: got %+v", id, out)
	}
	return h.review(id)
}

func (h home) review(id string) Review {
	h.Helper()
	r, err := h.s.Review(h.Context(), id)
	if err != nil {
		h.Fatal(err)
	}
	if c := r.Counts; c.New+c.Here+c.Left+c.Need != c.Lines || c.Lines != len(r.Lines.New)+len(r.Lines.Here)+len(r.Lines.Left)+len(r.Lines.Need) {
		h.Fatalf("the counts do not add up: %+v", c)
	}
	return r
}

func (h home) add(id string) {
	h.Helper()
	h.ok(h.s.Add(h.Context(), id, h.review(id).Stamp))
}

func (h home) decide(id string, d Decision, lines ...string) Review {
	h.Helper()
	h.ok(h.s.Decide(h.Context(), id, d, lines...))
	return h.review(id)
}

// change stores a transaction as another page would, or deletes it.
func (h home) change(id string, edit func(*domain.Transaction)) {
	h.Helper()
	h.ok(h.Kernel.Do(h.Context(), kernel.Command{Name: "test.change", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
		if edit == nil {
			_, err := kernel.Delete(tx, kernel.Transactions, id)
			return err
		}
		t, _, err := kernel.Get(tx, kernel.Transactions, id)
		if err != nil {
			return err
		}
		t.ID = id
		edit(&t)
		return kernel.Put(tx, kernel.Transactions, t)
	}}))
}

func (h home) typed(id string, date time.Time, name string, amount int64) {
	h.Helper()
	h.change(id, func(t *domain.Transaction) {
		t.AccountID, t.Date, t.Desc, t.Amount, t.Source = "checking", date, name, money.New(amount, "USD"), domain.TxnSourceManual
	})
}

// ledger lists what is booked, as "account day text amount", in a fixed order.
func (h home) ledger() []string {
	h.Helper()
	out := []string{}
	for _, t := range kerneltest.All(h, h.Fixture, kernel.Transactions) {
		out = append(out, strings.Join([]string{t.AccountID, t.Date.Format("01-02"), t.Desc, money.FormatMinor(t.Amount.Amount, 2)}, " "))
	}
	slices.Sort(out)
	return out
}

func (h home) want(lines ...string) {
	h.Helper()
	slices.Sort(lines)
	if got := h.ledger(); !slices.Equal(got, lines) && len(got)+len(lines) > 0 {
		h.Errorf("booked\n  %s\nwant\n  %s", strings.Join(got, "\n  "), strings.Join(lines, "\n  "))
	}
}

func refused(t *testing.T, err error, code string) {
	t.Helper()
	var invalid *kernel.InvalidError
	if !errors.As(err, &invalid) || invalid.Problems[0].Code != code {
		t.Errorf("got %v, want %s", err, code)
	}
}

const june = "06/15/2026,RENT,-900.00\n06/16/2026,SQ *COFFEE,-5.50\n06/16/2026,SQ *COFFEE,-5.50\n06/30/2026,PAY,2000.00\n"

var juneBooked = []string{
	"checking 06-15 RENT -900.00", "checking 06-16 SQ *COFFEE -5.50", "checking 06-16 SQ *COFFEE -5.50", "checking 06-30 PAY 2000.00",
}

func TestAFileIsAddedOnce(t *testing.T) {
	h := newHome(t)
	r := h.read("june", "checking", june)
	if r.Counts != (Counts{Lines: 4, New: 4}) || r.Sums.In.Amount != 2000_00 || r.Sums.Out.Amount != 911_00 ||
		r.Sums.Before.Amount != 1000_00 || r.Sums.After.Amount != 2089_00 {
		t.Fatalf("got %+v, %+v", r.Counts, r.Sums)
	}
	h.add("june")
	h.want(juneBooked...)
	_, err := h.s.Add(t.Context(), "june", r.Stamp)
	refused(t, err, ProblemFinished)

	again, err := h.s.Read(t.Context(), "other", File{Name: "copy.csv", Data: []byte("Date,Description,Amount\n" + june)})
	if err != nil || again.ImportID != "june" || !again.Finished || again.Known.IsZero() {
		t.Errorf("the same file: %+v, %v", again, err)
	}
	// The same lines in another file, with two more.
	longer := h.read("longer", "checking", june+"06/16/2026,SQ *COFFEE,-5.50\n07/01/2026,GYM,-30.00\n")
	if longer.Counts != (Counts{Lines: 6, New: 2, Here: 4}) {
		t.Fatalf("got %+v", longer.Counts)
	}
	h.add("longer")
	h.want(append(slices.Clone(juneBooked), "checking 06-16 SQ *COFFEE -5.50", "checking 07-01 GYM -30.00")...)
}

// Renaming, moving and changing an entry leaves it the entry of its line (#617).
func TestAChangedTransactionIsStillItsLine(t *testing.T) {
	h := newHome(t)
	h.read("june", "checking", june)
	h.add("june")
	rent := h.details("june").Lines.New[0].TransactionID
	h.change(rent, func(x *domain.Transaction) {
		x.Payee, x.Desc, x.AccountID, x.Amount, x.Date = "Landlord", "Our flat", "savings", money.New(-1, "USD"), on(time.May, 1)
	})
	r := h.read("again", "checking", june+"07/01/2026,GYM,-30.00\n")
	if r.Counts != (Counts{Lines: 5, New: 1, Here: 4}) {
		t.Errorf("got %+v", r.Counts)
	}
}

func (h home) details(id string) Details {
	h.Helper()
	d, err := h.s.Details(h.Context(), id)
	if err != nil {
		h.Fatal(err)
	}
	if c := d.Counts; c.New != len(d.Lines.New) || c.Here != len(d.Lines.Here) || c.Left != len(d.Lines.Left) {
		h.Fatalf("the counts do not fit the lines: %+v", c)
	}
	return d
}

func TestADeletedTransactionIsAskedAbout(t *testing.T) {
	h := newHome(t)
	h.read("june", "checking", "06/15/2026,RENT,-900.00\n")
	h.add("june")
	h.Clock.Set(on(time.July, 2))
	h.change(h.details("june").Lines.New[0].TransactionID, nil)
	r := h.read("again", "checking", "06/15/2026,RENT,-900.00\n07/01/2026,GYM,-30.00\n")
	if r.Counts.Need != 1 || r.Lines.Need[0].Doubt != DoubtDeleted || !r.Lines.Need[0].Deleted.Equal(on(time.July, 2)) {
		t.Fatalf("got %+v", r.Lines.Need)
	}
	_, err := h.s.Add(t.Context(), "again", r.Stamp)
	refused(t, err, ProblemOpen)
	id := r.Lines.Need[0].ID
	if r = h.decide("again", Decision{Kind: Leave}, id); r.Counts != (Counts{Lines: 2, New: 1, Left: 1}) {
		t.Errorf("left out: %+v", r.Counts)
	}
	if r = h.decide("again", Decision{Kind: Separate}, id); r.Counts.New != 2 {
		t.Errorf("added again: %+v", r.Counts)
	}
	h.add("again")
	h.want("checking 06-15 RENT -900.00", "checking 07-01 GYM -30.00")
}

// The trace that the model checker found: an entry of a file is deleted, the payment is typed in again,
// and "add it again" must not bring it a second time.
func TestWhatWasTypedInAgainIsNotAddedAgain(t *testing.T) {
	h := newHome(t)
	h.read("june", "checking", "06/15/2026,RENT,-900.00\n")
	h.add("june")
	h.change(h.details("june").Lines.New[0].TransactionID, nil)
	r := h.read("again", "checking", "06/15/2026,RENT,-900.00\n07/01/2026,GYM,-30.00\n")
	r = h.decide("again", Decision{Kind: Separate}, r.Lines.Need[0].ID)
	h.typed("hand", on(time.June, 15), "Rent", -900_00)
	_, err := h.s.Add(t.Context(), "again", r.Stamp)
	if !errors.Is(err, kernel.ErrConflict) {
		t.Fatalf("got %v, want a conflict", err)
	}
	if r = h.review("again"); r.Counts != (Counts{Lines: 2, New: 1, Here: 1}) {
		t.Errorf("got %+v", r.Counts)
	}
	h.add("again")
	h.want("checking 06-15 Rent -900.00", "checking 07-01 GYM -30.00")
}

func TestATypedPaymentWithAnotherNameOrDayIsAskedAbout(t *testing.T) {
	h := newHome(t)
	h.typed("hand", on(time.June, 13), "Blue Bottle", -5_50)
	r := h.read("june", "checking", "06/15/2026,SQ *BLUE BTL,-5.50\n06/16/2026,SQ *BLUE BTL,-5.50\n")
	if r.Counts != (Counts{Lines: 2, New: 1, Need: 1}) || r.Lines.Need[0].Doubt != DoubtSame || r.Lines.Need[0].Others[0].TransactionID != "hand" {
		t.Fatalf("got %+v", r.Lines)
	}
	first := r.Lines.Need[0].ID
	// When it is another payment, the other line is asked about it.
	if r = h.decide("june", Decision{Kind: Separate}, first); r.Counts.Need != 1 || r.Lines.Need[0].ID == first {
		t.Fatalf("got %+v", r.Lines)
	}
	if r = h.decide("june", Decision{Kind: Again}, first); r.Lines.Need[0].ID != first {
		t.Fatalf("taking the answer back: %+v", r.Lines)
	}
	if r = h.decide("june", Decision{Kind: Same}, first); r.Counts != (Counts{Lines: 2, New: 1, Here: 1}) {
		t.Fatalf("got %+v", r.Counts)
	}
	h.add("june")
	h.want("checking 06-13 Blue Bottle -5.50", "checking 06-16 SQ *BLUE BTL -5.50")
	// The answer is remembered.
	if r = h.read("again", "checking", "06/15/2026,SQ *BLUE BTL,-5.50\n"); r.Counts != (Counts{Lines: 1, Here: 1}) {
		t.Errorf("got %+v", r.Counts)
	}
}

// Duplicates lists the same pair when nobody was asked: another device imported the file. Here somebody answered.
func TestWhatIsAnotherPaymentIsNoQuestionOnDuplicates(t *testing.T) {
	for _, asked := range []bool{true, false} {
		h := newHome(t)
		if asked {
			h.typed("hand", on(time.June, 13), "Blue Bottle", -5_50)
		}
		r := h.read("june", "checking", "06/15/2026,SQ *BLUE BTL,-5.50\n")
		if asked {
			h.decide("june", Decision{Kind: Separate}, r.Lines.Need[0].ID)
		}
		h.add("june")
		if !asked {
			h.typed("hand", on(time.June, 13), "Blue Bottle", -5_50)
		}
		all, err := kernel.Query(t.Context(), h.Kernel, kernelread.KeptCopies)
		if err != nil || len(all) != 1 || all[0].Apart != asked {
			t.Errorf("asked %v: got %+v, %v", asked, all, err)
		}
	}
}

func TestTwoFilesInReviewAtOnce(t *testing.T) {
	h := newHome(t)
	h.read("first", "checking", june)
	stale := h.read("second", "checking", june+"07/01/2026,GYM,-30.00\n")
	h.add("first")
	if _, err := h.s.Add(t.Context(), "second", stale.Stamp); !errors.Is(err, kernel.ErrConflict) {
		t.Fatalf("got %v, want a conflict", err)
	}
	h.add("second")
	h.want(append(slices.Clone(juneBooked), "checking 07-01 GYM -30.00")...)

	// Taking the first one back leaves what the second one has as well.
	h.ok(h.s.TakeBack(t.Context(), "first", ChangedAsk))
	h.want(append(slices.Clone(juneBooked), "checking 07-01 GYM -30.00")...)
	if d := h.details("second"); d.Counts != (Counts{Lines: 5, New: 5}) {
		t.Errorf("got %+v", d.Counts)
	}
	h.ok(h.s.TakeBack(t.Context(), "second", ChangedAsk))
	h.want()
}

func TestTakingBackTouchesNothingElse(t *testing.T) {
	h := newHome(t)
	h.typed("before", on(time.June, 1), "Market", -10_00)
	h.read("june", "checking", june)
	h.add("june")
	h.typed("after", on(time.June, 20), "Cinema", -12_00)
	h.ok(h.s.TakeBack(t.Context(), "june", ChangedAsk))
	h.want("checking 06-01 Market -10.00", "checking 06-20 Cinema -12.00")
	if d := h.details("june"); d.CanTakeBack || !d.TakenBack || d.TakenBackAt.IsZero() || len(d.Lines.New) != 4 {
		t.Errorf("got %+v", d)
	}
	h.ok(h.s.TakeBack(t.Context(), "june", ChangedAsk)) // sent twice

	// After that it can be imported anew.
	if r := h.read("anew", "checking", june); r.Counts != (Counts{Lines: 4, New: 4}) {
		t.Errorf("got %+v", r.Counts)
	}
}

// Two files overlap and both are taken back, the later one first. Nobody deleted anything, so the next
// file is new, without a question. What a person did delete is still asked about.
func TestNothingIsLeftOfTwoImportsTakenBack(t *testing.T) {
	h := newHome(t)
	h.read("june", "checking", june)
	h.add("june")
	h.read("later", "checking", june+"07/01/2026,GYM,-30.00\n")
	h.add("later")
	h.ok(h.s.TakeBack(t.Context(), "later", ChangedAsk))
	back, err := h.s.TakeBack(t.Context(), "june", ChangedAsk)
	if err != nil {
		t.Fatal(err)
	}
	h.want()
	if r := h.read("anew", "checking", june); r.Counts != (Counts{Lines: 4, New: 4}) {
		t.Errorf("asked about what nobody deleted: %+v, %+v", r.Counts, r.Lines.Need)
	}

	// With the last step undone everything is there and known again.
	if _, err := h.Kernel.Undo(t.Context(), back); err != nil {
		t.Fatal(err)
	}
	if r := h.review("anew"); r.Counts != (Counts{Lines: 4, Here: 4}) {
		t.Errorf("after undoing: %+v", r.Counts)
	}
	rent := h.details("june").Lines.New[0].TransactionID
	h.change(rent, nil)
	h.ok(h.s.TakeBack(t.Context(), "june", ChangedAsk))
	r := h.review("anew")
	if r.Counts != (Counts{Lines: 4, New: 3, Need: 1}) || r.Lines.Need[0].Doubt != DoubtDeleted {
		t.Errorf("one was deleted by a person: %+v, %+v", r.Counts, r.Lines.Need)
	}
}

// Something else that runs in the same command files what an import adds. That is no change by a person,
// but what comes later is (#805).
func TestWhatTheSameCommandDidIsNoChange(t *testing.T) {
	h := newHome(t)
	files := kernel.Hook{Name: "test.file", Tables: []string{kernel.Transactions.Table()}, Run: func(tx *kernel.Tx) error {
		rows, err := kernel.Deltas(tx, kernel.Transactions)
		for _, d := range rows {
			if err == nil && d.Before == nil && d.After != nil {
				d.After.CategoryID, d.After.Tags = "home", []string{"new"}
				err = kernel.Put(tx, kernel.Transactions, *d.After)
			}
		}
		return err
	}}
	k, err := kernel.New(kernel.Config{Storage: h.Store, Clock: h.Clock, Identity: h.Identity,
		Reactions: append([]kernel.Hook{files}, Reactions()...), Invariants: Invariants(), VerifyReads: true})
	if err != nil {
		t.Fatal(err)
	}
	h.Kernel, h.s = k, newService(k, nil)
	h.read("june", "checking", june)
	h.add("june")
	rent := h.details("june").Lines.New[0].TransactionID
	if got := h.transaction(rent); got.CategoryID != "home" {
		t.Fatalf("nothing filed it: %+v", got)
	}
	h.ok(h.s.TakeBack(t.Context(), "june", ChangedAsk))
	h.want()

	h.read("again", "checking", june)
	h.add("again")
	h.change(h.details("again").Lines.New[0].TransactionID, func(t *domain.Transaction) { t.CategoryID = "food" })
	if _, err := h.s.TakeBack(t.Context(), "again", ChangedAsk); err == nil {
		t.Error("a person changed one, and nobody asked")
	}
}

// A payment was deleted, and a person had a second file book it again. It is that file's now, so it stays
// when the first one is taken back, also with a third file that has it too.
func TestWhatAnotherFileBookedAgainStays(t *testing.T) {
	for _, third := range []bool{false, true} {
		h := newHome(t)
		h.read("june", "checking", june)
		h.add("june")
		rent := h.details("june").Lines.New[0]
		h.change(rent.TransactionID, nil)
		r := h.read("summer", "checking", "06/15/2026,RENT,-900.00\n07/01/2026,GYM,-30.00\n")
		if len(r.Lines.Need) != 1 || r.Lines.Need[0].Doubt != DoubtDeleted {
			t.Fatalf("got %+v, %+v", r.Counts, r.Lines.Need)
		}
		h.decide("summer", Decision{Kind: Separate}, r.Lines.Need[0].ID)
		h.add("summer")
		if third {
			h.read("third", "checking", "06/15/2026,RENT,-900.00\n07/02/2026,TAXI,-9.00\n")
			h.add("third")
		}
		want := []string{"checking 06-15 RENT -900.00", "checking 07-01 GYM -30.00"}
		if third {
			want = append(want, "checking 07-02 TAXI -9.00")
		}

		back, err := h.s.TakeBack(t.Context(), "june", ChangedAsk)
		if err != nil {
			t.Fatal(err)
		}
		h.want(want...)
		if len(back.Notices) != 2 || !slices.ContainsFunc(back.Notices, func(n kernel.Notice) bool { return n.Code == NoticePassed && n.Args[0] == 1 }) {
			t.Errorf("it says %+v", back.Notices)
		}
		if d := h.details("summer"); d.Counts != (Counts{Lines: 2, New: 2}) || d.Lines.New[0].TransactionID != rent.TransactionID {
			t.Errorf("the second file has %+v, %+v", d.Counts, d.Lines.New)
		}
		if !third {
			h.ok(h.s.TakeBack(t.Context(), "summer", ChangedAsk))
			h.want()
		}
	}
}

// Of two coffees that look the same one was deleted, and a file with a single coffee was found to be the
// other. A file with both has one of them there, not two, and asks about the one that was deleted.
func TestOneEntryIsNotTwoLines(t *testing.T) {
	const coffee = "06/16/2026,SQ *COFFEE,-5.50\n"
	h := newHome(t)
	h.read("june", "checking", coffee+coffee)
	h.add("june")
	entries := h.details("june").Lines.New
	h.change(entries[0].TransactionID, nil)
	if r := h.read("one", "checking", coffee+"07/01/2026,GYM,-30.00\n"); r.Counts != (Counts{Lines: 2, New: 1, Here: 1}) {
		t.Fatalf("got %+v", r.Counts)
	}
	h.add("one")
	r := h.read("both", "checking", coffee+coffee+"07/02/2026,TAXI,-9.00\n")
	if r.Counts != (Counts{Lines: 3, New: 1, Here: 1, Need: 1}) || r.Lines.Need[0].Doubt != DoubtDeleted {
		t.Errorf("got %+v, %+v", r.Counts, r.Lines.Need)
	}

	// Two that a person merged are both that one.
	h = newHome(t)
	h.read("june", "checking", coffee+coffee)
	h.add("june")
	entries = h.details("june").Lines.New
	merged, err := importtrail.Gone{At: on(time.June, 20), Into: entries[1].TransactionID}.Text()
	if err != nil {
		t.Fatal(err)
	}
	h.change(entries[0].TransactionID, nil)
	h.Store.Write(t, "appkv", importtrail.Name(entries[0].TransactionID), merged)
	if r := h.read("both", "checking", coffee+coffee+"07/02/2026,TAXI,-9.00\n"); r.Counts != (Counts{Lines: 3, New: 1, Here: 2}) {
		t.Errorf("after merging got %+v, %+v", r.Counts, r.Lines.Need)
	}
}

// Somebody typed in one of two coffees that look the same and deleted the other, which came from a file. A
// file with both asks about the deleted one instead of booking it again.
func TestADeletedPaymentDoesNotComeBackBesideATypedOne(t *testing.T) {
	const coffee = "06/16/2026,SQ *COFFEE,-5.50\n"
	for name, need := range map[string]int{"SQ *COFFEE": 1, "By hand": 2} {
		h := newHome(t)
		h.read("june", "checking", coffee)
		h.add("june")
		h.typed("typed", on(time.June, 16), name, -5_50)
		h.change(h.details("june").Lines.New[0].TransactionID, nil)
		r := h.read("both", "checking", coffee+coffee)
		if r.Counts != (Counts{Lines: 2, Here: 2 - need, Need: need}) ||
			!slices.ContainsFunc(r.Lines.Need, func(l Line) bool { return l.Doubt == DoubtDeleted }) {
			t.Errorf("%s: got %+v, %+v", name, r.Counts, r.Lines.Need)
		}
	}
}

// The page says what was added, so only what it cannot know is a notice.
func TestWhatTakingBackSays(t *testing.T) {
	h := newHome(t)
	h.read("june", "checking", june)
	h.read("again", "checking", june+"07/01/2026,GYM,-30.00\n")
	added, err := h.s.Add(t.Context(), "june", h.review("june").Stamp)
	if err != nil || len(added.Notices) != 0 {
		t.Errorf("got %+v, %v", added.Notices, err)
	}
	h.add("again") // four of it were there
	for _, step := range []struct {
		id, code string
		count    int
	}{{"june", NoticePassed, 4}, {"again", NoticeTakenBack, 5}} {
		back, err := h.s.TakeBack(t.Context(), step.id, ChangedAsk)
		if err != nil || len(back.Notices) != 1 || back.Notices[0].Code != step.code || back.Notices[0].Args[0] != step.count {
			t.Errorf("%s: got %+v, %v", step.id, back.Notices, err)
		}
	}
}

func TestTakingBackAsksAboutChangedOnes(t *testing.T) {
	for how, want := range map[Changed][]string{ChangedKeep: {"checking 06-15 Our flat -900.00"}, ChangedRemove: nil} {
		h := newHome(t)
		h.read("june", "checking", june)
		h.add("june")
		id := h.details("june").Lines.New[0].TransactionID
		h.change(id, func(x *domain.Transaction) { x.Desc = "Our flat" })
		if d := h.details("june"); d.Changed != 1 {
			t.Errorf("changed: %d", d.Changed)
		}
		_, err := h.s.TakeBack(t.Context(), "june", ChangedAsk)
		refused(t, err, ProblemChanged)
		h.ok(h.s.TakeBack(t.Context(), "june", how))
		h.want(want...)
		// A transaction that was kept is still the line of the file.
		if r := h.read("anew", "checking", june); r.Counts.Here != len(want) || r.Counts.New != 4-len(want) {
			t.Errorf("%s: got %+v", how, r.Counts)
		}
	}
}

func TestUndoPutsTheReviewBack(t *testing.T) {
	h := newHome(t)
	h.read("june", "checking", june)
	receipt, err := h.s.Add(t.Context(), "june", h.review("june").Stamp)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := h.Kernel.Undo(t.Context(), receipt); err != nil {
		t.Fatal(err)
	}
	h.want()
	h.add("june")
	h.want(juneBooked...)
}

func TestATransferIsBookedOrLinkedOnBothSides(t *testing.T) {
	h := newHome(t)
	h.change("arrived", func(x *domain.Transaction) {
		x.AccountID, x.Date, x.Desc, x.Amount, x.CategoryID = "savings", on(time.June, 16), "DEPOSIT", money.New(200_00, "USD"), ""
	})
	r := h.read("june", "checking", "06/15/2026,TO SAVINGS,-200.00\n06/20/2026,TO SAVINGS,-50.00\n")
	if r.Counts != (Counts{Lines: 2, New: 1, Need: 1}) || r.Lines.Need[0].Doubt != DoubtTransfer {
		t.Fatalf("got %+v", r.Lines)
	}
	h.decide("june", Decision{Kind: Transfer}, r.Lines.Need[0].ID)
	h.decide("june", Decision{Kind: Transfer, AccountID: "savings"}, r.Lines.New[0].ID)
	h.add("june")
	h.want("checking 06-15 TO SAVINGS -200.00", "savings 06-16 DEPOSIT 200.00", "checking 06-20 TO SAVINGS -50.00", "savings 06-20 TO SAVINGS 50.00")
	for _, x := range kerneltest.All(t, h.Fixture, kernel.Transactions) {
		if !x.IsTransfer() || x.TransferGroupID == "" {
			t.Errorf("%s is no transfer", x.Desc)
		}
	}
	// The file of the other account finds its side.
	if r := h.read("savings", "savings", "06/16/2026,DEPOSIT,200.00\n06/21/2026,FROM CHECKING,50.00\n"); r.Counts.Here != 1 || r.Counts.Need != 1 ||
		r.Lines.Need[0].Doubt != DoubtSame {
		t.Errorf("got %+v", r.Lines)
	}
	h.ok(h.s.TakeBack(t.Context(), "june", ChangedAsk))
	h.want("savings 06-16 DEPOSIT 200.00")
	if x := kerneltest.All(t, h.Fixture, kernel.Transactions)[0]; x.IsTransfer() || x.TransferGroupID != "" {
		t.Errorf("still a transfer: %+v", x)
	}
}

func TestALineThatCannotBeReadIsAnswered(t *testing.T) {
	h := newHome(t)
	r := h.read("june", "checking", "06/15/2026,RENT,-900.00\nsoon,GYM,-30.00\n06/17/2026,TAXI,about 9\n")
	if r.Counts != (Counts{Lines: 3, New: 1, Need: 2}) || r.Lines.Need[0].Problem != UnreadableDay || r.Lines.Need[1].Problem != UnreadableAmount {
		t.Fatalf("got %+v", r.Lines.Need)
	}
	_, err := h.s.Decide(t.Context(), "june", Decision{Kind: Separate}, r.Lines.Need[0].ID)
	refused(t, err, ProblemDecision)
	amount := money.New(-30_00, "USD")
	edit := LineEdit{ID: r.Lines.Need[0].ID, Day: on(time.June, 20), Text: "Gym", Amount: &amount, CategoryID: "food"}
	h.ok(h.s.EditLine(t.Context(), "june", edit))
	h.decide("june", Decision{Kind: Leave}, r.Lines.Need[1].ID)
	h.add("june")
	h.want("checking 06-15 RENT -900.00", "checking 06-20 Gym -30.00")
	// The corrected line is known by what the file says.
	if r = h.read("again", "checking", "06/14/2026,OTHER,-1.00\nsoon,GYM,-30.00\n06/17/2026,TAXI,about 9\n"); r.Counts != (Counts{Lines: 3, New: 1, Here: 1, Left: 1}) {
		t.Errorf("got %+v", r.Counts)
	}
}

// Unreadable lines in a pasted plain-text statement never disappear: counts add up, Add waits, and
// left-out lines stay in history (#620).
func TestPastedStatementKeepsUnreadableLines(t *testing.T) {
	h := newHome(t)
	pasted := "06/15/2026 RENT -1,200.00\n06/16/2026 COFFEE -5.50\n06/17/2026 GROCERIES -42.00\n06/18/2026 TAXI about 9\n06/32/2026 GYM -30.00\n"
	if _, err := h.s.Read(t.Context(), "pasted", File{Data: []byte(pasted), AccountID: "checking"}); err != nil {
		t.Fatal(err)
	}
	r := h.review("pasted")
	if r.Counts != (Counts{Lines: 5, New: 3, Need: 2}) {
		t.Fatalf("got counts %+v, need %+v", r.Counts, r.Lines.Need)
	}
	if r.Lines.Need[0].Problem != UnreadableAmount || r.Lines.Need[1].Problem != UnreadableDay {
		t.Errorf("got need %+v", r.Lines.Need)
	}
	_, err := h.s.Add(t.Context(), "pasted", r.Stamp)
	refused(t, err, ProblemOpen)
	h.decide("pasted", Decision{Kind: Leave}, r.Lines.Need[0].ID, r.Lines.Need[1].ID)
	h.add("pasted")
	if d := h.details("pasted"); d.Counts != (Counts{Lines: 5, New: 3, Left: 2}) || len(d.Lines.Left) != 2 {
		t.Errorf("left-out lines not kept in details: %+v, %+v", d.Counts, d.Lines.Left)
	}
}

// A pasted plain-text statement in a currency without cents reads whole amounts when the account's
// currency is known, keeps unreadable lines visible, and never guesses for a currency with cents.
func TestPastedStatementInYenKeepsUnreadableLines(t *testing.T) {
	h := newHome(t)
	yen := domain.Account{
		ID: "yen", Name: "Tokyo Bank", Type: domain.TypeChecking, Class: domain.ClassAsset,
		OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared, Currency: "JPY",
		OpeningBalance: money.New(100000, "JPY"),
	}
	kerneltest.Seed(t, h.Fixture, kernel.Accounts, yen)

	pasted := strings.Join([]string{
		"Statement 06/01/2026 to 06/30/2026",
		"06/15 RAMEN -1,200 98,800",
		"06/16 COFFEE -450 98,350",
		"06/17 TAX 2026 -5000",
		"06/18 TRANSFER REF 987654 -¥3,500",
		"06/19 TAXI approx",
		"06/20 CARD ENDING 4821",
	}, "\n") + "\n"

	// For a USD account (or unknown currency), whole-number yen lines are refused rather than guessed.
	noCents := "Statement 06/01/2026 to 06/30/2026\n06/15 RAMEN -1200\n06/16 COFFEE -450\n06/17 TAX 2026 -5000\n"
	if _, err := h.s.Read(t.Context(), "wrong-cur", File{Data: []byte(noCents), AccountID: "checking"}); err == nil {
		t.Fatal("expected USD account to refuse whole-number yen lines")
	} else {
		refused(t, err, ProblemKind)
	}

	if _, err := h.s.Read(t.Context(), "yen-pasted", File{Data: []byte(pasted), AccountID: "yen"}); err != nil {
		t.Fatal(err)
	}
	r := h.review("yen-pasted")
	if r.Counts != (Counts{Lines: 6, New: 4, Need: 2}) {
		t.Fatalf("got counts %+v, new %+v, need %+v", r.Counts, r.Lines.New, r.Lines.Need)
	}
	if r.Lines.Need[0].Problem != UnreadableAmount || r.Lines.Need[1].Problem != UnreadableAmount {
		t.Errorf("got need %+v", r.Lines.Need)
	}
	wantNew := []struct {
		text   string
		amount int64
	}{
		{"RAMEN", -1200},
		{"COFFEE", -450},
		{"TAX 2026", -5000},
		{"TRANSFER REF 987654", -3500},
	}
	for i, w := range wantNew {
		got := r.Lines.New[i]
		if got.Text != w.text || got.Amount == nil || *got.Amount != money.New(w.amount, "JPY") {
			t.Errorf("new[%d] = (%q, %v), want (%q, JPY %d)", i, got.Text, got.Amount, w.text, w.amount)
		}
	}
	_, err := h.s.Add(t.Context(), "yen-pasted", r.Stamp)
	refused(t, err, ProblemOpen)
	h.decide("yen-pasted", Decision{Kind: Leave}, r.Lines.Need[0].ID, r.Lines.Need[1].ID)
	h.add("yen-pasted")
	if d := h.details("yen-pasted"); d.Counts != (Counts{Lines: 6, New: 4, Left: 2}) {
		t.Errorf("details counts = %+v", d.Counts)
	}
}

// How pasted statements read whole-number amounts follows the household's currency units, not
// a fixed currency table: KRW without decimals reads 12,000 as 12000, while KRW kept in TwoDecimals
// behaves like a currency with cents.
func TestPastedStatementInKRWRespectsHouseholdUnits(t *testing.T) {
	wholePasted := strings.Join([]string{
		"Statement 06/01/2026 to 06/30/2026",
		"06/15 CAFE 12,000",
		"06/16 METRO -1,400",
		"06/17 CARD ENDING 4821",
	}, "\n") + "\n"

	t.Run("KRW without decimals reads 12,000 as 12000", func(t *testing.T) {
		h := newHome(t)
		won := account("won", "Seoul Bank", domain.TypeChecking, 0)
		won.Currency, won.OpeningBalance.Currency = "KRW", "KRW"
		kerneltest.Seed(t, h.Fixture, kernel.Accounts, won)

		if _, err := h.s.Read(t.Context(), "krw-whole", File{Data: []byte(wholePasted), AccountID: "won"}); err != nil {
			t.Fatal(err)
		}
		r := h.review("krw-whole")
		if r.Counts != (Counts{Lines: 3, New: 2, Need: 1}) {
			t.Fatalf("got counts %+v, new %+v, need %+v", r.Counts, r.Lines.New, r.Lines.Need)
		}
		if r.Lines.New[0].Amount == nil || *r.Lines.New[0].Amount != money.New(12000, "KRW") {
			t.Errorf("line 1 amount = %v, want KRW 12000", r.Lines.New[0].Amount)
		}
		if r.Lines.New[1].Amount == nil || *r.Lines.New[1].Amount != money.New(-1400, "KRW") {
			t.Errorf("line 2 amount = %v, want KRW -1400", r.Lines.New[1].Amount)
		}
		if r.Lines.Need[0].Problem != UnreadableAmount {
			t.Errorf("line 3 problem = %q, want %q", r.Lines.Need[0].Problem, UnreadableAmount)
		}
	})

	t.Run("KRW with TwoDecimals behaves like a currency with cents", func(t *testing.T) {
		h := newHome(t)
		h.Store.Write(t, "settings", "app", settings.Settings{BaseCurrency: "USD", TwoDecimals: []string{"KRW"}})
		won := account("won", "Seoul Bank", domain.TypeChecking, 0)
		won.Currency, won.OpeningBalance.Currency = "KRW", "KRW"
		kerneltest.Seed(t, h.Fixture, kernel.Accounts, won)

		if _, err := h.s.Read(t.Context(), "krw-whole", File{Data: []byte(wholePasted), AccountID: "won"}); err != nil {
			t.Fatal(err)
		}
		whole := h.review("krw-whole")
		if whole.Counts != (Counts{Lines: 3, New: 2, Need: 1}) {
			t.Fatalf("got counts %+v, new %+v, need %+v", whole.Counts, whole.Lines.New, whole.Lines.Need)
		}
		if got := whole.Lines.New[0].Amount; got == nil || *got != money.New(1200000, "KRW") {
			t.Errorf("12,000 = %v, want KRW 1200000 (12,000.00)", got)
		}
		if got := whole.Lines.New[1].Amount; got == nil || *got != money.New(-140000, "KRW") {
			t.Errorf("-1,400 = %v, want KRW -140000 (-1,400.00)", got)
		}

		centsPasted := strings.Join([]string{
			"Statement 06/01/2026 to 06/30/2026",
			"06/15 CAFE 12,000.00",
			"06/16 METRO -1,400.50",
			"06/17 ANNUAL FEE 2026",
		}, "\n") + "\n"
		if _, err := h.s.Read(t.Context(), "krw-cents", File{Data: []byte(centsPasted), AccountID: "won"}); err != nil {
			t.Fatal(err)
		}
		r := h.review("krw-cents")
		if r.Counts != (Counts{Lines: 3, New: 2, Need: 1}) {
			t.Fatalf("got counts %+v, new %+v, need %+v", r.Counts, r.Lines.New, r.Lines.Need)
		}
		if r.Lines.New[0].Amount == nil || *r.Lines.New[0].Amount != money.New(1200000, "KRW") {
			t.Errorf("line 1 amount = %v, want KRW 1200000 (12,000.00)", r.Lines.New[0].Amount)
		}
		if r.Lines.New[1].Amount == nil || *r.Lines.New[1].Amount != money.New(-140050, "KRW") {
			t.Errorf("line 2 amount = %v, want KRW -140050 (-1,400.50)", r.Lines.New[1].Amount)
		}
		if r.Lines.Need[0].Problem != UnreadableAmount {
			t.Errorf("line 3 problem = %q, want %q", r.Lines.Need[0].Problem, UnreadableAmount)
		}
	})
}

// Taking back still works after more than five later imports, an unfinished review survives a
// reload, and two categories with the same name are kept apart by id (#621).
func TestTakeBackAfterSixImportsReloadAndDuplicateCategoryNames(t *testing.T) {
	t.Run("take back the first of six sequential imports", func(t *testing.T) {
		h := newHome(t)
		for i := 1; i <= 6; i++ {
			id := "imp" + string(rune('0'+i))
			day := "06/1" + string(rune('2'+i)) + "/2026"
			h.read(id, "checking", day+",SHOP "+id+",-"+string(rune('0'+i))+".00\n")
			h.add(id)
		}
		h.ok(h.s.TakeBack(t.Context(), "imp1", ChangedAsk))
		h.want(
			"checking 06-14 SHOP imp2 -2.00",
			"checking 06-15 SHOP imp3 -3.00",
			"checking 06-16 SHOP imp4 -4.00",
			"checking 06-17 SHOP imp5 -5.00",
			"checking 06-18 SHOP imp6 -6.00",
		)
	})

	t.Run("an unfinished review survives a fresh service", func(t *testing.T) {
		h := newHome(t)
		r := h.read("draft", "checking", "06/15/2026,CAFE,-5.50\n06/16/2026,TAXI,-12.00\n")
		h.ok(h.s.Categorize(t.Context(), "draft", "food", r.Lines.New[0].ID))
		h.decide("draft", Decision{Kind: Leave}, r.Lines.New[1].ID)

		reloaded := newService(h.Kernel, nil)
		got, err := reloaded.Review(t.Context(), "draft")
		if err != nil {
			t.Fatal(err)
		}
		if got.Counts != (Counts{Lines: 2, New: 1, Left: 1}) || got.Lines.New[0].CategoryID != "food" {
			t.Errorf("after reload got counts %+v, new %+v", got.Counts, got.Lines.New)
		}
	})

	t.Run("two categories with the same name stay distinct by id", func(t *testing.T) {
		h := newHome(t)
		kerneltest.Seed(t, h.Fixture, kernel.Categories, domain.Category{ID: "food-dup", Name: "Food", Kind: domain.KindExpense})
		r := h.read("cats", "checking", "06/15/2026,BISTRO,-18.00\n")
		h.ok(h.s.Categorize(t.Context(), "cats", "food-dup", r.Lines.New[0].ID))
		if got := h.review("cats"); got.Lines.New[0].CategoryID != "food-dup" {
			t.Fatalf("review mixed up categories: %+v", got.Lines.New[0])
		}
		h.add("cats")
		txns := kerneltest.All(t, h.Fixture, kernel.Transactions)
		if len(txns) != 1 || txns[0].CategoryID != "food-dup" {
			t.Errorf("booked category %q, want food-dup", txns[0].CategoryID)
		}
	})

	t.Run("joining a transfer clears category, splits, money back, bill and subscription", func(t *testing.T) {
		h := newHome(t)
		kerneltest.Seed(t, h.Fixture, kernel.Transactions, domain.Transaction{
			ID: "sav-in", AccountID: "savings", Date: on(time.June, 15), Desc: "Transfer",
			Amount: money.New(250_00, "USD"), CategoryID: "food", MoneyBack: true,
			BillAccountID: "card", SubscriptionName: "Gym",
		})
		r := h.read("join", "checking", "06/15/2026,TO SAVINGS,-250.00\n")
		line := slices.Concat(r.Lines.Need, r.Lines.New, r.Lines.Here, r.Lines.Left)[0]
		h.decide("join", Decision{Kind: Transfer, TransactionID: "sav-in"}, line.ID)
		h.add("join")

		got := h.transaction("sav-in")
		if got.HasTransferExtras() {
			t.Fatalf("transfer leg still carries payment extras: %+v", got)
		}
		if got.CategoryID != "" || len(got.Splits) != 0 || got.MoneyBack || got.BillAccountID != "" || got.SubscriptionName != "" {
			t.Fatalf("expected all payment extras cleared, got %+v", got)
		}
		h.ok(h.s.TakeBack(t.Context(), "join", ChangedAsk))
		restored := h.transaction("sav-in")
		if restored.IsTransfer() || restored.CategoryID != "food" || !restored.MoneyBack || restored.BillAccountID != "card" || restored.SubscriptionName != "Gym" {
			t.Fatalf("TakeBack did not restore joined transaction: %+v", restored)
		}
	})

	t.Run("income category is refused on outgoing statement line and receipt part", func(t *testing.T) {
		h := newHome(t)
		r := h.read("dir", "checking", "06/15/2026,SHOP,-18.00\n")
		if _, err := h.s.Categorize(t.Context(), "dir", "pay", r.Lines.New[0].ID); !errors.Is(err, kernel.ErrInvalid) {
			t.Fatalf("Categorize accepted income category on outgoing statement line: %v", err)
		}
		if _, err := h.s.EditLine(t.Context(), "dir", LineEdit{
			ID: r.Lines.New[0].ID, Day: on(time.June, 15), Text: "SHOP", Amount: usd(-18_00), CategoryID: "pay",
		}); !errors.Is(err, kernel.ErrInvalid) {
			t.Fatalf("EditLine accepted income category on outgoing statement line: %v", err)
		}
		rec := h.receipt("rec-dir", "SHOP\n06/15/2026\nItem 18.00\nTOTAL 18.00\n", File{})
		if _, err := h.s.Categorize(t.Context(), "rec-dir", "pay", rec.Receipt.Lines[0].ID); !errors.Is(err, kernel.ErrInvalid) {
			t.Fatalf("Categorize accepted income category on receipt part: %v", err)
		}
	})
}
