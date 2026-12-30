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

const (
	romaPending = "2026-06-14,ROMA TRATTORIA,-40.00,Pending"
	romaDone    = "2026-06-14,ROMA TRATTORIA,-48.00,Posted"
	shop        = "2026-06-13,SHOP,-7.00,Posted"
)

// asksSettled says in short which payment each line is asked about, and which other ones are shown beside it.
func asksSettled(r Review) []string {
	out := []string{}
	for _, l := range r.Lines.Need {
		text := l.Text + " " + plain(*l.Amount) + " " + string(l.Doubt) + ":"
		for _, o := range l.Others {
			text += " " + plain(o.Amount)
		}
		if l.KeepsAmount {
			text += " keeps"
		}
		out = append(out, text)
	}
	return out
}

func plain(m money.Money) string { return money.FormatMinor(m.Amount, 2) + " " + m.Currency }

func (h home) asks(where string, r Review, want ...string) {
	h.Helper()
	if got := asksSettled(r); !slices.Equal(got, want) {
		h.Fatalf("%s: the review asks %q, want %q", where, got, want)
	}
}

// A payment came while it was pending, and the next file has it with a tip. The review asks, never decides, and a yes gives
// the payment its final amount. An Undo and taking the import back return exactly what was there.
func TestAPendingPaymentThatSettlesWithAnotherAmount(t *testing.T) {
	h := newHome(t)
	h.said("one", romaPending, shop)
	h.add("one")
	booked := kerneltest.All(t, h.Fixture, kernel.Transactions)

	r := h.said("two", romaDone, shop)
	h.asks("the next file", r, "ROMA TRATTORIA -48.00 USD settled: -40.00 USD")
	if len(r.SameIDs) != 0 || r.Counts != (Counts{Lines: 2, Here: 1, Need: 1}) {
		t.Errorf("it can be answered without looking: %v, %+v", r.SameIDs, r.Counts)
	}
	if _, err := h.s.Add(t.Context(), "two", r.Stamp); err == nil {
		t.Error("it is added without an answer")
	}
	roma := r.Lines.Need[0].ID
	if r = h.decide("two", Decision{Kind: Separate}, roma); len(r.Lines.New) != 1 {
		t.Errorf("another payment: %+v", r.Counts)
	}
	r = h.decide("two", Decision{Kind: Again}, roma)
	r = h.decide("two", Decision{Kind: Same}, roma)
	if len(r.Lines.Here) != 2 || r.Lines.Here[0].Was == nil || r.Lines.Here[0].Was.Amount != -40_00 {
		t.Fatalf("the same payment: %+v", r.Lines.Here)
	}
	if r.Sums.Before.Amount != 953_00 || r.Sums.After.Amount != 945_00 {
		t.Errorf("the account goes from %v to %v", r.Sums.Before, r.Sums.After)
	}
	added, err := h.s.Add(t.Context(), "two", r.Stamp)
	h.ok(added, err)
	h.want("checking 06-13 SHOP -7.00", "checking 06-14 ROMA TRATTORIA -48.00")
	if l := h.details("two").Lines.Here[0]; l.Was == nil || l.Was.Amount != -40_00 {
		t.Errorf("the finished import says %+v", l)
	}
	if d := h.details("one"); d.Changed != 0 {
		t.Errorf("the first import counts %d changes", d.Changed)
	}
	undone, err := h.Kernel.Undo(t.Context(), added)
	h.ok(undone, err)
	if got := kerneltest.All(t, h.Fixture, kernel.Transactions); !equalRows(got, booked) {
		t.Errorf("undone: %+v", got)
	}
	h.add("two")
	h.ok(h.s.TakeBack(t.Context(), "two", ChangedAsk))
	if got := kerneltest.All(t, h.Fixture, kernel.Transactions); !equalRows(got, booked) {
		t.Errorf("taken back: %+v", got)
	}
	if d := h.details("one"); d.Changed != 0 {
		t.Errorf("after that the first import counts %d changes", d.Changed)
	}
}

// Who has it is asked for each line by the nearest payment. What is certain goes first, and what was answered is not asked again.
func TestWhichPendingPaymentItIs(t *testing.T) {
	for name, c := range map[string]struct {
		first, next []string
		want        []string
		unsettled   int
	}{
		"the nearest day": {
			[]string{romaPending, "2026-06-12,ROMA TRATTORIA,-12.00,Pending"}, []string{"2026-06-15,ROMA TRATTORIA,-48.00,Posted", "2026-06-12,ROMA TRATTORIA,-15.00,Posted"},
			[]string{"ROMA TRATTORIA -48.00 USD settled: -40.00 USD", "ROMA TRATTORIA -15.00 USD settled: -12.00 USD"}, 0},
		"one line for two": {
			[]string{romaPending, "2026-06-14,ROMA TRATTORIA,-12.00,Pending"}, []string{romaDone},
			[]string{"ROMA TRATTORIA -48.00 USD settled: -40.00 USD -12.00 USD"}, 0},
		"two lines for one": {
			[]string{romaPending}, []string{romaDone, "2026-06-15,ROMA TRATTORIA,-9.00,Posted"},
			[]string{"ROMA TRATTORIA -48.00 USD settled: -40.00 USD"}, 0},
		"the same amount is the same payment": {
			[]string{romaPending}, []string{"2026-06-14,ROMA TRATTORIA,-40.00,Posted", romaDone}, nil, 0},
		"the bank still has it as pending": {[]string{romaPending}, []string{romaPending, romaDone}, nil, 0},
		"a longer name": {
			[]string{romaPending}, []string{"2026-06-15,ROMA TRATTORIA BERLIN,-48.00,Posted"},
			nil, 0}, // the file begins after the day, so nobody knows whether the other one is gone
		"a longer name, and the day is there": {
			[]string{romaPending, shop}, []string{shop, "2026-06-15,ROMA TRATTORIA BERLIN,-48.00,Posted"},
			[]string{"ROMA TRATTORIA BERLIN -48.00 USD settled: -40.00 USD"}, 0},
		"another shop":      {[]string{romaPending}, []string{"2026-06-14,MILANO,-48.00,Posted"}, nil, 1},
		"money that came":   {[]string{romaPending}, []string{"2026-06-14,ROMA TRATTORIA,48.00,Posted"}, nil, 1},
		"too far away":      {[]string{romaPending, shop}, []string{shop, "2026-06-20,ROMA TRATTORIA,-48.00,Posted"}, nil, 1},
		"it disappears":     {[]string{romaPending, shop}, []string{shop, "2026-06-20,TAXI,-9.00,Posted"}, nil, 1},
		"not covered":       {[]string{romaPending, shop}, []string{"2026-06-15,ROMA TRATTORIA,-48.00,Posted"}, nil, 0},
		"it was called off": {[]string{romaPending}, []string{"2026-06-14,ROMA TRATTORIA,-40.00,Declined"}, nil, 0},
	} {
		t.Run(name, func(t *testing.T) {
			h := newHome(t)
			h.said("one", c.first...)
			h.add("one")
			r := h.said("two", c.next...)
			if got := asksSettled(r); !slices.Equal(got, c.want) {
				t.Errorf("the review asks %q, want %q", got, c.want)
			}
			if len(r.Unsettled) != c.unsettled {
				t.Errorf("the review says that these are gone: %+v", r.Unsettled)
			}
		})
	}
}

// A person who says no to the first line is asked about the second one, and after that nobody asks again.
func TestAnotherLineIsAskedAboutAfterANo(t *testing.T) {
	h := newHome(t)
	h.said("one", romaPending)
	h.add("one")
	lines := []string{romaDone, "2026-06-15,ROMA TRATTORIA,-9.00,Posted"}
	r := h.said("two", lines...)
	r = h.decide("two", Decision{Kind: Separate}, r.Lines.Need[0].ID)
	h.asks("after a no", r, "ROMA TRATTORIA -9.00 USD settled: -40.00 USD")
	h.decide("two", Decision{Kind: Separate}, r.Lines.Need[0].ID)
	h.add("two")
	r = h.said("three", append(lines, shop)...)
	h.asks("the file after that", r)
	if r.Counts.New != 1 || len(r.Unsettled) != 1 {
		t.Errorf("got %+v, %+v", r.Counts, r.Unsettled)
	}
}

// Two files that say nothing about pending payments tell it too when they are written the same way: a bank lists what it
// booked in every file. In a file of another kind the payment can have another name.
func TestAPaymentThatIsGoneFromTheNextFile(t *testing.T) {
	h := newHome(t)
	h.read("one", "checking", "2026-06-13,SHOP,-7.00\n2026-06-14,ROMA TRATTORIA,-40.00\n")
	h.add("one")
	r := h.read("two", "checking", "2026-06-13,SHOP,-7.00\n2026-06-15,ROMA TRATTORIA,-48.00\n")
	h.asks("written the same way", r, "ROMA TRATTORIA -48.00 USD settled: -40.00 USD")
	if len(r.Unsettled) != 0 {
		t.Errorf("nobody said that it was pending: %+v", r.Unsettled)
	}
	r = h.said("three", shop, "2026-06-15,ROMA TRATTORIA,-48.00,Posted")
	h.asks("written in another way", r)
}

// Who takes the metro every day has the same shop in every file, and the last day of a file is not over yet.
func TestTheSameShopOnTheNextDayIsAnotherPayment(t *testing.T) {
	for _, amount := range []string{"-2.75", "-3.50"} {
		h := newHome(t)
		h.read("one", "checking", "2026-06-09,METRO,-2.75\n2026-06-10,METRO,-2.75\n")
		h.add("one")
		r := h.read("two", "checking", "2026-06-10,METRO,-2.75\n2026-06-10,METRO,"+amount+"\n2026-06-11,METRO,"+amount+"\n")
		h.asks(amount, r)
		if r.Counts.New != 2 || r.Counts.Here != 1 {
			t.Errorf("%s: %+v", amount, r.Counts)
		}
	}
}

// The newer file came first. The older one still has the payment as pending, and the amount that is there stays.
func TestAnOlderFileDoesNotChangeTheFinalAmount(t *testing.T) {
	h := newHome(t)
	h.said("new", romaDone, shop)
	h.add("new")
	booked := kerneltest.All(t, h.Fixture, kernel.Transactions)
	r := h.said("old", romaPending, shop)
	h.asks("the older file", r, "ROMA TRATTORIA -40.00 USD settled: -48.00 USD keeps")
	if r = h.decide("old", Decision{Kind: Same}, r.Lines.Need[0].ID); len(r.Lines.Here) != 2 || r.Lines.Here[0].Was != nil {
		t.Fatalf("got %+v", r.Lines)
	}
	h.add("old")
	if got := kerneltest.All(t, h.Fixture, kernel.Transactions); !equalRows(got, booked) {
		t.Errorf("the books changed: %+v", got)
	}
}

// Files that nobody marked say it by their last day: the one that goes on for longer is the newer one.
func TestTheFileThatGoesOnForLongerIsTheNewerOne(t *testing.T) {
	h := newHome(t)
	h.read("new", "checking", "2026-06-13,SHOP,-7.00\n2026-06-15,ROMA TRATTORIA,-48.00\n2026-06-20,TAXI,-9.00\n")
	h.add("new")
	r := h.read("old", "checking", "2026-06-13,SHOP,-7.00\n2026-06-14,ROMA TRATTORIA,-40.00\n")
	h.asks("the older file", r, "ROMA TRATTORIA -40.00 USD settled: -48.00 USD keeps")
}

// settledTwice has the payment pending in one file, and with its final amount in two.
func settledTwice(t *testing.T) home {
	h := newHome(t)
	h.said("one", romaPending, shop)
	h.add("one")
	r := h.said("two", romaDone, shop)
	h.decide("two", Decision{Kind: Same}, r.Lines.Need[0].ID)
	h.add("two")
	r = h.said("three", romaDone, "2026-06-16,TAXI,-9.00,Posted")
	h.counts("the third file", r.Counts, Counts{Lines: 2, New: 1, Here: 1})
	h.add("three")
	return h
}

// Whichever of the files is taken back: the payment has the amount that the files which are left say.
func TestTheAmountIsWhatTheFilesThatAreLeftSay(t *testing.T) {
	const roma40, roma48, goods, taxi = "checking 06-14 ROMA TRATTORIA -40.00", "checking 06-14 ROMA TRATTORIA -48.00", "checking 06-13 SHOP -7.00", "checking 06-16 TAXI -9.00"
	for _, c := range []struct {
		back []string
		want [][]string
	}{
		{[]string{"two", "three", "one"}, [][]string{{goods, roma48, taxi}, {goods, roma40}, nil}},
		{[]string{"three", "two", "one"}, [][]string{{goods, roma48}, {goods, roma40}, nil}},
		{[]string{"one", "two", "three"}, [][]string{{goods, roma48, taxi}, {roma48, taxi}, nil}},
		{[]string{"one", "three", "two"}, [][]string{{goods, roma48, taxi}, {goods, roma48}, nil}},
	} {
		h := settledTwice(t)
		for i, id := range c.back {
			h.ok(h.s.TakeBack(t.Context(), id, ChangedAsk))
			if got := h.ledger(); !slices.Equal(got, c.want[i]) {
				t.Errorf("%v: after %s there is %q, want %q", c.back, id, got, c.want[i])
			}
		}
	}
}

// The newer file came first and booked the payment. Once it is gone, the older one is all there is to go by.
func TestTheOlderFileIsLeft(t *testing.T) {
	const roma40, roma48 = "checking 06-14 ROMA TRATTORIA -40.00", "checking 06-14 ROMA TRATTORIA -48.00"
	for name, again := range map[string]bool{"two files": false, "and a third one": true} {
		t.Run(name, func(t *testing.T) {
			h := newHome(t)
			h.said("new", romaDone)
			h.add("new")
			r := h.said("old", romaPending)
			h.decide("old", Decision{Kind: Same}, r.Lines.Need[0].ID)
			h.add("old")
			if again {
				h.said("newest", romaDone, "2026-06-16,TAXI,-9.00,Declined")
				h.add("newest")
			}
			h.ok(h.s.TakeBack(t.Context(), "new", ChangedAsk))
			if again {
				h.want(roma48)
				h.ok(h.s.TakeBack(t.Context(), "newest", ChangedAsk))
			}
			h.want(roma40)
			if d := h.details("old"); d.Changed != 0 {
				t.Errorf("it counts %d changes", d.Changed)
			}
			h.ok(h.s.TakeBack(t.Context(), "old", ChangedAsk))
			h.want()
		})
	}
}

// What a person typed in has the amount that they typed once no file has the payment. What they made of it by hand
// stays, also when a file says the same.
func TestAnAmountOfAPersonComesBack(t *testing.T) {
	const roma40, roma48 = "checking 06-14 ROMA TRATTORIA -40.00", "checking 06-14 ROMA TRATTORIA -48.00"
	h := newHome(t)
	h.typed("typed", time.Date(2026, 6, 14, 0, 0, 0, 0, time.UTC), "ROMA TRATTORIA", -40_00)
	h.said("one", romaPending)
	h.add("one")
	r := h.said("two", romaDone)
	h.decide("two", Decision{Kind: Same}, r.Lines.Need[0].ID)
	h.add("two")
	h.ok(h.s.TakeBack(t.Context(), "one", ChangedAsk))
	h.want(roma48)
	h.ok(h.s.TakeBack(t.Context(), "two", ChangedAsk))
	h.want(roma40)

	// The amount changed twice, and the file in between came last.
	h = newHome(t)
	h.typed("typed", time.Date(2026, 6, 14, 0, 0, 0, 0, time.UTC), "ROMA TRATTORIA", -40_00)
	h.said("one", romaPending)
	h.add("one")
	for _, file := range [][2]string{{"three", romaDone}, {"two", "2026-06-14,ROMA TRATTORIA,-45.00,Pending"}} {
		r = h.said(file[0], file[1])
		h.decide(file[0], Decision{Kind: Same}, r.Lines.Need[0].ID)
		h.add(file[0])
		h.want(roma48)
	}
	h.ok(h.s.TakeBack(t.Context(), "three", ChangedAsk))
	h.want("checking 06-14 ROMA TRATTORIA -45.00")
	h.ok(h.s.TakeBack(t.Context(), "two", ChangedAsk))
	h.want(roma40)

	// It changed twice, and the files go in the order in which they came.
	h = newHome(t)
	h.typed("typed", time.Date(2026, 6, 14, 0, 0, 0, 0, time.UTC), "ROMA TRATTORIA", -40_00)
	h.said("one", romaPending)
	h.add("one")
	for _, file := range [][2]string{{"two", "2026-06-14,ROMA TRATTORIA,-45.00,Pending"}, {"three", romaDone}} {
		r = h.said(file[0], file[1])
		h.decide(file[0], Decision{Kind: Same}, r.Lines.Need[0].ID)
		h.add(file[0])
	}
	for _, id := range []string{"one", "two"} {
		h.ok(h.s.TakeBack(t.Context(), id, ChangedAsk))
		h.want(roma48)
	}
	h.ok(h.s.TakeBack(t.Context(), "three", ChangedAsk))
	h.want(roma40)

	h = newHome(t)
	h.said("one", romaPending)
	h.add("one")
	h.change(h.booked("ROMA TRATTORIA").ID, func(t *domain.Transaction) { t.Amount = money.New(-48_00, "USD") })
	r = h.said("two", romaDone)
	h.asks("the file that agrees with the person", r, "ROMA TRATTORIA -48.00 USD same: -48.00 USD")
	h.decide("two", Decision{Kind: Same}, r.Lines.Need[0].ID)
	h.add("two")
	h.ok(h.s.TakeBack(t.Context(), "two", ChangedAsk))
	h.want(roma48)
}

// A split keeps its proportions, and its lines come back to the cent. Another amount that a person entered since stays.
func TestTakingBackTheFinalAmountOfASplit(t *testing.T) {
	split := func(t *domain.Transaction) {
		t.SetSplits([]domain.CategorySplit{{CategoryID: "food", Amount: money.New(-13_33, "USD")}, {CategoryID: "home", Amount: money.New(-13_34, "USD")}, {CategoryID: "food", Amount: money.New(-13_33, "USD")}})
	}
	for _, byHand := range []bool{false, true} {
		h := newHome(t)
		h.said("one", romaPending)
		h.add("one")
		id := h.booked("ROMA TRATTORIA").ID
		h.change(id, split)
		r := h.said("two", romaDone)
		h.decide("two", Decision{Kind: Same}, r.Lines.Need[0].ID)
		h.add("two")
		now := h.transaction(id)
		if total, err := domain.SplitsTotalChecked(now.Splits); err != nil || total != now.Amount || now.Amount.Amount != -48_00 {
			t.Fatalf("%v is divided into %v", now.Amount, now.Splits)
		}
		want := []int64{-13_33, -13_34, -13_33}
		if byHand {
			want = []int64{-50_00}
			h.change(id, func(t *domain.Transaction) {
				t.SetSplits(nil)
				t.Amount = money.New(-50_00, "USD")
			})
		}
		h.ok(h.s.TakeBack(t.Context(), "two", ChangedAsk))
		now = h.transaction(id)
		if got := partsOf(now); byHand && now.Amount.Amount != want[0] || !byHand && !slices.Equal(got, want) {
			t.Errorf("by hand %v: got %v and %v", byHand, now.Amount, got)
		}
	}
}

// A card that keeps its debt above zero gets the amount in its own sign.
func TestAPendingPaymentOfACard(t *testing.T) {
	h := newHome(t)
	const head = "Date,Description,Amount,Status\n"
	h.file("one", "card", head+romaPending+"\n")
	h.add("one")
	h.Clock.Set(h.Kernel.Now().Add(time.Minute))
	r := h.file("two", "card", head+romaDone+"\n")
	h.asks("the card", r, "ROMA TRATTORIA -48.00 USD settled: -40.00 USD")
	was := h.booked("ROMA TRATTORIA").Amount.Amount
	h.decide("two", Decision{Kind: Same}, r.Lines.Need[0].ID)
	h.add("two")
	if got := h.booked("ROMA TRATTORIA").Amount.Amount; got*40 != was*48 {
		t.Errorf("the card has %d, and had %d", got, was)
	}
}

// A person had already entered the final amount. A file of another kind says the old one a day later, and once a
// person has said that it is the same payment, the review does not ask again.
func TestAnAnswerHoldsForAnAmountThatOnlyAFileSaid(t *testing.T) {
	h := newHome(t)
	h.said("one", "2026-06-14,ROMA TRATTORIA,-40.00,Posted")
	h.add("one")
	h.change(h.booked("ROMA TRATTORIA").ID, func(t *domain.Transaction) { t.Amount = money.New(-48_00, "USD") })
	r := h.read("two", "checking", "2026-06-15,ROMA TRATTORIA,-40.00\n")
	h.asks("the other file", r, "ROMA TRATTORIA -40.00 USD same: -48.00 USD")
	if r = h.decide("two", Decision{Kind: Same}, r.Lines.Need[0].ID); r.Counts.Here != 1 {
		t.Errorf("it asks again: %+v", r.Counts)
	}
}
