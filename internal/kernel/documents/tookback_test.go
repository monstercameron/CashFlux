// SPDX-License-Identifier: MIT

package documents

import (
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/kernelread/aidesk"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/settings"
)

// said is a file of a bank that says of each line whether the payment is pending, done or taken back.
func (h home) said(id string, lines ...string) Review {
	h.Helper()
	h.Clock.Set(h.Kernel.Now().Add(time.Minute)) // Files are added one after the other.
	return h.file(id, "checking", "Date,Description,Amount,Status\n"+strings.Join(lines, "\n")+"\n")
}

// saysTaken says in short what the review has to say: of each payment that the bank took back its name, or "several".
func saysTaken(r Review) []string {
	out := []string{}
	for _, l := range r.Lines.Left {
		switch b := l.TookBack; {
		case b == nil:
		case b.Payment == nil:
			out = append(out, "several")
		default:
			out = append(out, b.Payment.Name+" "+b.Payment.Day.Format("01-02")+" "+string(b.Answer))
		}
	}
	return out
}

const (
	hotelPending  = "2026-06-14,HOTEL,-90.00,Pending"
	hotelDone     = "2026-06-14,HOTEL,-90.00,Completed"
	hotelReverted = "2026-06-14,HOTEL,-90.00,Reverted"
	taxi          = "2026-06-15,TAXI,-9.00,Completed"
)

// A payment came with one file while it was pending, and the next file says that the bank took it back. The review
// names it, and it goes only when a person says so. Taking the import back or undoing it brings it back.
func TestAPaymentThatTheBankTookBack(t *testing.T) {
	h := newHome(t)
	h.said("one", hotelPending)
	h.add("one")
	booked := kerneltest.All(t, h.Fixture, kernel.Transactions)

	r := h.said("two", hotelReverted, taxi)
	if got := saysTaken(r); !slices.Equal(got, []string{"HOTEL 06-14 "}) || r.TookBack != 1 || r.Counts != (Counts{Lines: 2, New: 1, Left: 1}) {
		t.Fatalf("the review says %v, %d to look at, %+v", got, r.TookBack, r.Counts)
	}
	if b := r.Lines.Left[0].TookBack; b.Payment.Amount.Amount != -90_00 || b.Side != nil || b.Matched {
		t.Errorf("got %+v", b)
	}
	if r.Sums.After.Amount != 1000_00-90_00-9_00 {
		t.Errorf("the balance would be %v while nobody has said anything", r.Sums.After)
	}
	h.add("two")
	h.want("checking 06-14 HOTEL -90.00", "checking 06-15 TAXI -9.00")
	h.ok(h.s.TakeBack(t.Context(), "two", ChangedAsk))

	r = h.said("three", hotelReverted, taxi, "")
	hotel := r.Lines.Left[0].ID
	if r = h.decide("three", Decision{Kind: Leave}, hotel); r.TookBack != 0 || !slices.Equal(saysTaken(r), []string{"HOTEL 06-14 leave"}) {
		t.Errorf("it stays: %d to look at, %v", r.TookBack, saysTaken(r))
	}
	if r = h.decide("three", Decision{Kind: Again}, hotel); r.TookBack != 1 {
		t.Errorf("asked again: %d to look at", r.TookBack)
	}
	if r = h.decide("three", Decision{Kind: TakeOut}, hotel); r.TookBack != 0 || r.Sums.After.Amount != 1000_00-9_00 || r.Sums.Out.Amount != 9_00 {
		t.Errorf("it goes: %d to look at, %+v", r.TookBack, r.Sums)
	}
	added, err := h.s.Add(t.Context(), "three", r.Stamp)
	if err != nil || len(added.Notices) != 1 || added.Notices[0].Code != NoticeTakenOut {
		t.Fatalf("got %+v, %v", added.Notices, err)
	}
	h.want("checking 06-15 TAXI -9.00")
	if b := h.details("three").Lines.Left[0].TookBack; b == nil || b.Answer != TakeOut || b.Payment.Name != "HOTEL" {
		t.Errorf("the finished import says %+v", b)
	}
	undone, err := h.Kernel.Undo(t.Context(), added)
	h.ok(undone, err)
	if got := kerneltest.All(t, h.Fixture, kernel.Transactions); !equalRows(got, booked) {
		t.Errorf("undone: %+v, want %+v", got, booked)
	}
	if r = h.review("three"); !slices.Equal(saysTaken(r), []string{"HOTEL 06-14 take-out"}) {
		t.Errorf("the review does not know the answer any more: %v", saysTaken(r))
	}
	h.add("three")
	h.ok(h.s.TakeBack(t.Context(), "three", ChangedAsk))
	if got := kerneltest.All(t, h.Fixture, kernel.Transactions); !equalRows(got, booked) {
		t.Errorf("taken back: %+v, want %+v", got, booked)
	}
	if d := h.details("one"); d.Changed != 0 {
		t.Errorf("the first import counts %d changes", d.Changed)
	}
}

func equalRows(a, b []domain.Transaction) bool {
	return slices.EqualFunc(a, b, func(a, b domain.Transaction) bool {
		return a.ID == b.ID && print(a) == print(b) && a.SourceDocID == b.SourceDocID
	})
}

// Which payment a line is about, after the files and typed payments before it. Nothing is said of one that went
// through after the bank had declined it, of one that is another line of the file, or of one that a question is about.
func TestWhichPaymentTheBankTookBack(t *testing.T) {
	const reverted = "HOTEL 06-14 "
	for name, c := range map[string]struct {
		typed  func(h home)
		before [][]string
		after  func(h home)
		file   []string
		want   []string
	}{
		"nothing is booked":                   {file: []string{hotelReverted}},
		"it was booked":                       {before: [][]string{{hotelPending}}, file: []string{hotelReverted}, want: []string{reverted}},
		"nobody took it out the last time":    {before: [][]string{{hotelPending}, {hotelReverted}}, file: []string{hotelReverted, taxi}, want: []string{reverted}},
		"it was tried again in this file":     {before: [][]string{{hotelPending}}, file: []string{hotelReverted, hotelDone}},
		"it was tried again in the same file": {before: [][]string{{hotelReverted, hotelDone}, {hotelDone}}, file: []string{hotelReverted}},
		"it was tried again in a later file":  {before: [][]string{{hotelReverted}, {hotelDone}}, file: []string{hotelReverted, taxi}},
		"two are alike":                       {before: [][]string{{hotelPending, hotelPending}}, file: []string{hotelReverted}, want: []string{"several"}},
		"two are alike and one is there":      {before: [][]string{{hotelPending, hotelPending}}, file: []string{hotelReverted, hotelDone}, want: []string{reverted}},
		"two lines and one payment":           {before: [][]string{{hotelPending}}, file: []string{hotelReverted, hotelReverted}, want: []string{reverted}},
		"another amount":                      {before: [][]string{{"2026-06-14,HOTEL,-91.00,Pending"}}, file: []string{hotelReverted}},
		"money that came in":                  {before: [][]string{{"2026-06-14,HOTEL,90.00,Pending", taxi}}, file: []string{hotelReverted}},
		"another name on its day":             {before: [][]string{{"2026-06-14,HTL 4711,-90.00,Pending"}}, file: []string{hotelReverted}, want: []string{"HTL 4711 06-14 "}},
		"typed in two days before": {typed: func(h home) { h.typed("t", on(time.June, 12), "Hotel", -90_00) },
			file: []string{hotelReverted}, want: []string{"Hotel 06-12 "}},
		"typed in two days before by another name": {typed: func(h home) { h.typed("t", on(time.June, 12), "Rent", -90_00) }, file: []string{hotelReverted}},
		"typed in a month before":                  {typed: func(h home) { h.typed("t", on(time.May, 14), "Hotel", -90_00) }, file: []string{hotelReverted}},
		"a correction of the balance": {typed: func(h home) {
			h.typed("t", on(time.June, 14), "Hotel", -90_00)
			h.change("t", func(x *domain.Transaction) { x.BalanceCheckpointAt = on(time.June, 14) })
		}, file: []string{hotelReverted}},
		"a person moved it to another account": {before: [][]string{{hotelPending}}, after: func(h home) {
			h.change(h.details("beforea").Lines.New[0].TransactionID, func(x *domain.Transaction) { x.AccountID = "savings" })
		}, file: []string{hotelReverted}},
		"a question is about it": {typed: func(h home) { h.typed("t", on(time.June, 14), "Hotel Paris", -90_00) },
			file: []string{hotelReverted, "2026-06-14,HTL 4711,-90.00,Completed"}},
	} {
		h := newHome(t)
		if c.typed != nil {
			c.typed(h)
		}
		for i, lines := range c.before {
			id := "before" + string(rune('a'+i))
			h.said(id, lines...)
			h.add(id)
		}
		if c.after != nil {
			c.after(h)
		}
		if got := saysTaken(h.said("file", c.file...)); !slices.Equal(got, append([]string{}, c.want...)) {
			t.Errorf("%s: the review says %q, want %q", name, got, c.want)
		}
	}
}

// Once the payment is out, neither that file nor another one with the line has anything to say.
func TestAPaymentIsTakenOutOnce(t *testing.T) {
	h := newHome(t)
	h.said("one", hotelPending)
	h.add("one")
	r := h.said("two", hotelReverted)
	h.decide("two", Decision{Kind: TakeOut}, r.Lines.Left[0].ID)
	h.add("two")
	h.want()
	if r = h.said("three", hotelReverted, taxi); len(saysTaken(r)) != 0 || r.Counts != (Counts{Lines: 2, New: 1, Left: 1}) {
		t.Errorf("the next file: %v, %+v", saysTaken(r), r.Counts)
	}
	h.refusesTakeOut("three", r.Lines.Left[0].ID)
	h.refusesTakeOut("three", r.Lines.New[0].ID)
	if r = h.said("four", hotelPending, taxi); len(r.Lines.Need) != 1 || r.Lines.Need[0].Doubt != DoubtDeleted {
		t.Errorf("an older file is not asked about: %+v", r.Counts)
	}
}

func (h home) refusesTakeOut(id, line string) {
	h.Helper()
	_, err := h.s.Decide(h.Context(), id, Decision{Kind: TakeOut}, line)
	refused(h.T, err, ProblemDecision)
}

// A yes is for the payment that was named. When another one can be meant since, or it changed, the person looks again.
func TestAYesIsForThePaymentThatWasNamed(t *testing.T) {
	h := newHome(t)
	h.said("one", hotelPending)
	h.add("one")
	r := h.said("two", hotelReverted)
	hotel := r.Lines.Left[0]
	r = h.decide("two", Decision{Kind: TakeOut, TransactionID: hotel.TookBack.Payment.TransactionID}, hotel.ID)
	h.typed("typed", on(time.June, 14), "Hotel", -90_00)
	if _, err := h.s.Add(t.Context(), "two", r.Stamp); err == nil {
		t.Error("it was added although the review says something else now")
	}
	if r = h.review("two"); !slices.Equal(saysTaken(r), []string{"several"}) || r.TookBack != 1 {
		t.Errorf("got %v, %d to look at", saysTaken(r), r.TookBack)
	}
	h.refusesTakeOut("two", hotel.ID)
	h.change("typed", nil)
	r = h.review("two")
	h.change(hotel.TookBack.Payment.TransactionID, func(x *domain.Transaction) { x.Note = "ask for the money" })
	if _, err := h.s.Add(t.Context(), "two", r.Stamp); err == nil {
		t.Error("it was added although the payment changed")
	}
	h.add("two")
	h.want()
}

// What was one side of a transfer goes with the other side, unless a file of the other account has that. Then it
// stays as a payment of its own, and is the other side again when the import is taken back.
func TestATransferThatTheBankTookBack(t *testing.T) {
	for _, c := range []struct {
		name   string
		file   bool // the savings account has a file with its side
		edited bool // a person changes the side that stayed
		gone   bool // and here deletes it
	}{{name: "both go"}, {name: "one stays", file: true}, {name: "one stays and is changed", file: true, edited: true}, {name: "one stays and is deleted", file: true, gone: true}} {
		h := newHome(t)
		r := h.said("one", "2026-06-14,TO SAVINGS,-200.00,Pending")
		h.decide("one", Decision{Kind: Transfer, AccountID: "savings"}, r.Lines.New[0].ID)
		h.add("one")
		if c.file {
			r = h.read("savings", "savings", "06/14/2026,FROM CHECKING,200.00\n06/15/2026,FEE,-1.00\n")
			for _, l := range r.Lines.Need {
				h.decide("savings", Decision{Kind: Same}, l.ID)
			}
			h.add("savings")
		}
		before := kerneltest.All(t, h.Fixture, kernel.Transactions)

		r = h.said("two", "2026-06-14,TO SAVINGS,-200.00,Reverted")
		b := r.Lines.Left[0].TookBack
		if b == nil || b.Side == nil || b.Side.AccountID != "savings" || b.SideStays != c.file {
			t.Fatalf("%s: got %+v", c.name, b)
		}
		h.decide("two", Decision{Kind: TakeOut}, r.Lines.Left[0].ID)
		h.add("two")
		if !c.file {
			h.want()
		} else if side := h.transaction(b.Side.TransactionID); side.IsTransfer() || side.Amount.Amount != 200_00 {
			t.Errorf("%s: the other side is %+v", c.name, side)
		}
		switch {
		case c.edited:
			h.change(b.Side.TransactionID, func(x *domain.Transaction) { x.Note, x.CategoryID = "for the holidays", "food" })
		case c.gone:
			h.change(b.Side.TransactionID, nil)
		}
		h.ok(h.s.TakeBack(t.Context(), "two", ChangedAsk))
		after := kerneltest.All(t, h.Fixture, kernel.Transactions)
		switch payment := h.transaction(b.Payment.TransactionID); {
		case c.gone:
			if payment.IsTransfer() || payment.Amount.Amount != -200_00 {
				t.Errorf("%s: got %+v", c.name, payment)
			}
		case c.edited:
			if side := h.transaction(b.Side.TransactionID); side.TransferGroupID != payment.TransferGroupID || side.TransferAccountID != "checking" || side.CategoryID != "" || side.Note == "" {
				t.Errorf("%s: got %+v", c.name, side)
			}
		default:
			if !equalRows(after, before) {
				t.Errorf("%s: got %+v, want %+v", c.name, after, before)
			}
			if c.file && h.details("savings").Changed != 0 {
				t.Errorf("%s: the file of the other side counts it as changed", c.name)
			}
		}
	}
}

// The payment comes back unless it does not belong there any more. What it names may be gone by then.
func TestWhenAPaymentThatWasTakenOutComesBack(t *testing.T) {
	for name, c := range map[string]struct {
		meanwhile func(h home)
		want      []string
	}{
		"nothing happened":            {func(home) {}, []string{"checking 06-14 HOTEL -90.00"}},
		"its own file was taken back": {func(h home) { h.ok(h.s.TakeBack(h.Context(), "one", ChangedRemove)) }, nil},
		"another file booked it anew": {func(h home) {
			r := h.said("again", hotelPending, taxi)
			h.decide("again", Decision{Kind: Separate}, r.Lines.Need[0].ID)
			h.add("again")
		}, []string{"checking 06-14 HOTEL -90.00", "checking 06-15 TAXI -9.00"}},
		"its categories were deleted": {func(h home) {
			h.ok(h.Kernel.Do(h.Context(), kernel.Command{Name: "test.delete", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
				_, err := kernel.Delete(tx, kernel.Categories, "food")
				return err
			}}))
		}, []string{"checking 06-14 HOTEL -90.00"}},
	} {
		h := newHome(t)
		h.said("one", hotelPending)
		h.add("one")
		id := h.details("one").Lines.New[0].TransactionID
		h.change(id, func(x *domain.Transaction) {
			x.SetSplits([]domain.CategorySplit{{CategoryID: "food", Amount: money.New(-60_00, "USD")}, {CategoryID: "home", Amount: money.New(-30_00, "USD")}})
		})
		r := h.said("two", hotelReverted)
		h.decide("two", Decision{Kind: TakeOut}, r.Lines.Left[0].ID)
		h.add("two")
		c.meanwhile(h)
		h.ok(h.s.TakeBack(t.Context(), "two", ChangedAsk))
		h.want(c.want...)
		if name == "its categories were deleted" {
			if s := h.transaction(id).Splits; len(s) != 2 || s[0].CategoryID != "" || s[1].CategoryID != "home" {
				t.Errorf("%s: it is divided into %+v", name, s)
			}
		}
	}
}

// dropOfDeleted does what other areas do when a payment is deleted: its ties go, and a shared cost is no payment now.
func dropOfDeleted(tx *kernel.Tx) error {
	deltas, err := kernel.Deltas(tx, kernel.Transactions)
	if err != nil {
		return err
	}
	cost, there, err := kernel.Get(tx, kernel.SharedExpenses, "cost")
	if err != nil || !there || !slices.ContainsFunc(deltas, func(d kernel.Delta[domain.Transaction]) bool { return d.After == nil && d.ID == cost.TransactionID }) {
		return err
	}
	if _, err := kernel.Delete(tx, kernel.TxnLinks, "bill"); err != nil {
		return err
	}
	if _, err := kernel.Delete(tx, kernel.DebtPayments, "paid"); err != nil {
		return err
	}
	if err := writeJSON(tx, oneOffKey, domain.RegularSpendOverrides{}); err != nil {
		return err
	}
	cost.TransactionID = ""
	return kernel.Put(tx, kernel.SharedExpenses, cost)
}

// What a payment was tied to comes back with it, and the review says that a match with a statement would open.
func TestWhatATakenOutPaymentWasTiedToComesBack(t *testing.T) {
	f := kerneltest.New(t, func(c *kernel.Config) {
		c.Reactions = append([]kernel.Hook{{Name: "test.drop", Tables: []string{kernel.Transactions.Table()}, Run: dropOfDeleted}}, Reactions()...)
	})
	f.Clock.Set(on(time.July, 1).Add(10 * time.Hour))
	matched := account("checking", "Checking", domain.TypeChecking, 1000_00)
	matched.Reconciliations = []domain.Reconciliation{{At: on(time.July, 1), StatementDate: on(time.June, 30), StatementBalance: money.New(910_00, "USD")}}
	kerneltest.Seed(t, f, kernel.Categories, domain.Category{ID: "trips", Name: "Trips", Kind: domain.KindExpense})
	kerneltest.Seed(t, f, kernel.Accounts, matched, account("card", "Card", domain.TypeCreditCard, 0))
	kerneltest.Seed(t, f, kernel.Recurring, domain.Recurring{ID: "gym", Label: "Gym", AccountID: "checking", Amount: money.New(-90_00, "USD"), Cadence: domain.CadenceMonthly, NextDue: on(time.June, 15)})
	f.Store.Write(t, "settings", "app", settings.Settings{BaseCurrency: "USD"})
	h := home{t, f, newService(f.Kernel, aidesk.New(f.Kernel, nil))}

	h.said("one", hotelPending)
	h.add("one")
	id := h.details("one").Lines.New[0].TransactionID
	h.change(id, func(x *domain.Transaction) {
		x.Payee, x.Desc, x.Cleared, x.CategoryID = "Our weekend", "Our weekend", true, "trips"
	})
	kerneltest.Seed(t, f, kernel.TxnLinks, domain.TxnLink{ID: "bill", Kind: domain.TxnLinkBillMatch, TxnIDs: []string{id}, RecurringID: "gym", OccurrenceDate: on(time.June, 15)})
	kerneltest.Seed(t, f, kernel.DebtPayments, domain.DebtPaymentLink{ID: "paid", TransactionIDs: []string{id}, DebtAccountID: "card", Currency: "USD", PrincipalMinor: 90_00})
	kerneltest.Seed(t, f, kernel.SharedExpenses, domain.SharedExpense{ID: "cost", TransactionID: id})
	h.ok(h.Kernel.Do(t.Context(), kernel.Command{Name: "test.oneOff", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
		return writeJSON(tx, oneOffKey, domain.RegularSpendOverrides{OneOffTransactionIDs: []string{id}})
	}}))
	links, costs := h.linked(), kerneltest.All(t, f, kernel.SharedExpenses)

	// The bank has it a day later, in a file that covers the day before too. Only the name in the first file says
	// that it is this one.
	r := h.said("two", "2026-06-13,TAXI,-9.00,Completed", "2026-06-15,HOTEL,-90.00,Reverted")
	if !slices.Equal(saysTaken(r), []string{"Our weekend 06-14 "}) || !r.Lines.Left[0].TookBack.Matched {
		t.Fatalf("the review says %v, %+v", saysTaken(r), r.Lines.Left[0].TookBack)
	}
	h.decide("two", Decision{Kind: TakeOut}, r.Lines.Left[0].ID)
	h.add("two")
	if len(h.linked()) != 0 {
		t.Fatalf("still tied: %+v", h.linked())
	}
	h.ok(h.Kernel.Do(t.Context(), kernel.Command{Name: "test.delete", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
		_, err := kernel.Delete(tx, kernel.Categories, "trips")
		return err
	}}))
	h.ok(h.s.TakeBack(t.Context(), "two", ChangedAsk))
	if got := h.transaction(id); got.CategoryID != "" || got.Desc != "Our weekend" || !got.Cleared {
		t.Errorf("it came back as %+v", got)
	}
	if !reflect.DeepEqual(h.linked(), links) || !reflect.DeepEqual(kerneltest.All(t, f, kernel.SharedExpenses), costs) {
		t.Errorf("tied to %+v, want %+v and %+v", h.linked(), links, costs)
	}
	h.ok(h.Kernel.Do(t.Context(), kernel.Command{Name: "test.look", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
		var regular domain.RegularSpendOverrides
		if _, err := readJSON(tx, oneOffKey, &regular); err != nil {
			return err
		}
		if !slices.Equal(regular.OneOffTransactionIDs, []string{id}) {
			t.Errorf("left out of regular spending: %v", regular.OneOffTransactionIDs)
		}
		return nil
	}}))
}

// The newer file came first: it says that the bank took the payment back, and the older file still has it as pending.
// Booking it needs a yes, whichever way it is answered the file is known, and its Undo is exact.
func TestAnOlderFileDoesNotBookWhatTheBankTookBack(t *testing.T) {
	for name, older := range map[string]string{"pending": hotelPending, "no word": "2026-06-14,HOTEL,-90.00,"} {
		t.Run(name, func(t *testing.T) {
			h := newHome(t)
			h.said("newer", hotelReverted, taxi)
			h.add("newer")
			before := kerneltest.All(t, h.Fixture, kernel.Transactions)

			r := h.said("older", "2026-06-13,CAFE,-4.00,Completed", older)
			if r.Counts != (Counts{Lines: 2, New: 1, Need: 1}) {
				t.Fatalf("the review counts %+v", r.Counts)
			}
			line := r.Lines.Need[0]
			if line.Doubt != DoubtCalledOff || line.CalledOff != "Reverted" || line.CalledOffIn == "" || line.Text != "HOTEL" {
				t.Errorf("got %+v", line)
			}
			if left := h.decide("older", Decision{Kind: Leave}, line.ID); left.Counts.Need != 0 || left.Counts.Left != 1 {
				t.Errorf("left out, the review counts %+v", left.Counts)
			}
			if r = h.decide("older", Decision{Kind: Again}, line.ID); r.Counts.Need != 1 {
				t.Errorf("asked again, the review counts %+v", r.Counts)
			}
			if r = h.decide("older", Decision{Kind: Separate}, line.ID); r.Counts.New != 2 {
				t.Errorf("with a yes the review counts %+v", r.Counts)
			}
			added, err := h.s.Add(t.Context(), "older", r.Stamp)
			h.ok(added, err)
			h.want("checking 06-13 CAFE -4.00", "checking 06-14 HOTEL -90.00", "checking 06-15 TAXI -9.00")
			h.ok(h.Kernel.Undo(t.Context(), added))
			if got := kerneltest.All(t, h.Fixture, kernel.Transactions); !equalRows(got, before) {
				t.Errorf("undone: %+v, want %+v", got, before)
			}
		})
	}
}

// What went through when it was tried again is booked without a question.
func TestAPaymentThatWasTriedAgainNeedsNoAnswer(t *testing.T) {
	const declined, through = "2026-06-14,HOTEL,-90.00,Declined", "2026-06-14,HOTEL,-90.00,Completed"
	for name, lines := range map[string][]string{
		"the same day, and the file has both":           {declined, through},
		"the same day":                                  {through},
		"another day that the first file does not have": {"2026-06-16,HOTEL,-90.00,Pending"},
		"another amount":                                {"2026-06-14,HOTEL,-91.00,Pending"},
	} {
		h := newHome(t)
		h.said("first", declined)
		h.add("first")
		if r := h.said("second", lines...); r.Counts.Need != 0 || r.Counts.New != 1 {
			t.Errorf("%s: the review counts %+v", name, r.Counts)
		}
	}
}

// One payment that was called off asks about one line only, and not once its import was taken back.
func TestOnlyWhatWasCalledOffIsAsked(t *testing.T) {
	h := newHome(t)
	h.said("newer", hotelReverted)
	h.add("newer")
	if r := h.said("older", hotelPending, hotelPending); r.Counts.Need != 1 || r.Counts.New != 1 {
		t.Errorf("of two that look the same: %+v", r.Counts)
	}
	h.ok(h.s.TakeBack(t.Context(), "newer", ChangedAsk))
	if r := h.review("older"); r.Counts.Need != 0 || r.Counts.New != 2 {
		t.Errorf("without the newer file: %+v", r.Counts)
	}
}
