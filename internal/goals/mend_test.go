// SPDX-License-Identifier: MIT

package goals

import (
	"errors"
	"maps"
	"slices"
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
)

// mend puts what two devices did together: the goals of one and the purchases of the other.
func (b *book) mend(today int, now ...TransactionChange) int {
	b.t.Helper()
	for _, c := range now {
		b.purchases[c.After.ID] = c
	}
	var all []domain.Transaction
	for _, c := range b.purchases {
		all = append(all, *c.After)
	}
	out, err := b.funds(today).Mend(all, func(id string) (*domain.Transaction, Refunds, error) {
		return b.purchases[id].After, b.purchases[id].RefundsAfter, nil
	})
	b.take(out, err)
	return len(out.Goals)
}

func TestMend(t *testing.T) {
	dearer := func(t *domain.Transaction, amount int64) TransactionChange {
		next := *t
		next.Amount = money.New(-amount, "USD")
		return TransactionChange{After: &next}
	}
	t.Run("a purchase that was corrected before its day", func(t *testing.T) {
		b := bookOf(t, carFund("fund", 500))
		bought := boughtOn("a", 200, 10)
		b.enter(5, bought, Refunds{})
		b.settle(12)
		if b.mend(12, dearer(bought, 350)); b.goals[0].Spent[0].Amount.Amount != 350 {
			t.Errorf("paid %+v", b.goals[0].Spent)
		}
		b.holds("paid anew", 150)
		if again := b.mend(12); again != 0 {
			t.Errorf("mending twice changes %d goals", again)
		}
	})
	t.Run("money that was linked before the day", func(t *testing.T) {
		b := bookOf(t, carFund("fund", 500))
		bought := boughtOn("a", 200, 10)
		b.enter(5, bought, Refunds{})
		b.settle(12)
		b.mend(12, TransactionChange{After: bought, RefundsAfter: refundOf(bought, 80, 11)})
		b.holds("the refund came back", 380)
		b.mend(12, TransactionChange{After: bought, RefundsAfter: refundOf(bought, 80, 14)})
		b.holds("it comes later", 300)
		b.settle(14)
		b.holds("it came", 380)
		b.mend(14, TransactionChange{After: bought})
		b.holds("the link is gone", 300)
	})
	t.Run("what fits stays, also when something is due", func(t *testing.T) {
		b := bookOf(t, carFund("fund", 500))
		b.enter(5, boughtOn("a", 200, 5), Refunds{})
		b.enter(5, boughtOn("b", 100, 10), Refunds{})
		if changed := b.mend(12); changed != 0 {
			t.Errorf("changed %d goals", changed)
		}
	})
	t.Run("what is due comes first", func(t *testing.T) {
		b := bookOf(t, carFund("fund", 500))
		early, next := boughtOn("a", 400, 5), boughtOn("b", 300, 10)
		b.enter(5, early, Refunds{})
		b.enter(5, next, Refunds{})
		b.mend(12, TransactionChange{After: early, RefundsAfter: refundOf(early, 400, 11)})
		b.holds("the later purchase got the 100 that were there on its day", 400)
	})
	t.Run("every goal waits for what is dated ahead", func(t *testing.T) {
		b := bookOf(t, carFund("one", 500), carFund("two", 500))
		bought := boughtOn("a", 700, 10)
		b.purchases["a"] = TransactionChange{After: bought}
		if b.mend(5) != 2 || b.mend(5) != 0 {
			t.Error("both goals wait for it, and only once")
		}
		b.settle(10)
		b.holds("both pay", 0, 300)
	})
	t.Run("entries from before", func(t *testing.T) {
		b := bookOf(t, carFund("fund", 500))
		bought := boughtOn("a", 200, 5)
		b.enter(5, bought, Refunds{})
		b.goals[0].Spent[0].Basis = ""
		if changed := b.mend(12, dearer(bought, 350)); changed != 0 {
			t.Error("nobody knows what the purchase was then")
		}
	})
	t.Run("what cannot be read", func(t *testing.T) {
		b, broken := bookOf(t, carFund("fund", 500)), errors.New("broken")
		b.enter(5, boughtOn("a", 200, 5), Refunds{})
		if _, err := b.funds(9).Mend(nil, func(string) (*domain.Transaction, Refunds, error) { return nil, Refunds{}, broken }); !errors.Is(err, broken) {
			t.Errorf("err = %v", err)
		}
		if out, err := b.funds(9).Mend(nil, func(string) (*domain.Transaction, Refunds, error) { return nil, Refunds{}, nil }); err != nil || len(out.Goals) != 0 {
			t.Errorf("a purchase that is gone: %v, %v", out, err)
		}
	})
}

// side is what a device has, to be compared with after a sync.
func (b *book) side() Side {
	all, by := slices.Clone(b.goals), map[string]*domain.Transaction{}
	for id, c := range b.purchases {
		by[id] = c.After
	}
	return Side{Goals: all, Transaction: func(id string) *domain.Transaction { return by[id] }}
}

// mendWith puts the purchases of other devices into the goals of b, compared with sides.
func (b *book) mendWith(today int, others []*book, sides ...Side) {
	b.t.Helper()
	for _, other := range others {
		maps.Copy(b.purchases, other.purchases)
	}
	var all []domain.Transaction
	for _, id := range slices.Sorted(maps.Keys(b.purchases)) {
		all = append(all, *b.purchases[id].After)
	}
	b.take(b.funds(today).Mend(all, func(id string) (*domain.Transaction, Refunds, error) {
		return b.purchases[id].After, b.purchases[id].RefundsAfter, nil
	}, sides...))
}

func TestMendComparesBothSides(t *testing.T) {
	t.Run("a purchase that the goals do not know", func(t *testing.T) {
		here, there := bookOf(t, carFund("fund", 500)), bookOf(t, carFund("fund", 500))
		here.enter(5, boughtOn("mine", 200, 5), Refunds{})
		there.enter(5, boughtOn("theirs", 100, 5), Refunds{})
		mine := here.side()
		here.mendWith(6, []*book{there}, mine, there.side())
		here.holds("both are paid", 200)
	})
	t.Run("a purchase of two goals that came from two sides", func(t *testing.T) {
		start := func() *book { return bookOf(t, carFund("one", 500), carFund("two", 500)) }
		here, there := start(), start()
		here.enter(5, boughtOn("a", 700, 5), Refunds{})
		mine, theirs := here.side(), there.side()
		here.goals[1] = there.goals[1] // the second goal is that of the device without the purchase
		here.mendWith(6, nil, mine, theirs)
		here.holds("the second one pays its part again", 0, 300)
	})
	// Both entered a purchase that the goal cannot pay with the other one. The one that a side paid comes before
	// one that nobody paid, although its day is later.
	t.Run("in the order in which goals paid", func(t *testing.T) {
		here, there := bookOf(t, carFund("fund", 500)), bookOf(t, carFund("fund", 500))
		here.enter(8, boughtOn("mine", 400, 8), Refunds{})
		there.enter(8, boughtOn("another", 300, 2), Refunds{})
		mine, theirs := here.side(), there.side()
		here.goals = bookOf(t, carFund("fund", 500)).goals // both have to be paid again
		here.mendWith(9, []*book{there}, mine, theirs)
		if paid := here.goals[0].Spent; len(paid) == 0 || paid[0].TransactionID != "mine" || paid[0].Amount.Amount != 400 {
			t.Errorf("paid %+v", paid)
		}
		here.holds("nothing is left", 0)
	})
	// Of 80 that came back, this goal got 50, because it was full or another one is gone. One device that did
	// everything is right; between two, what the refund is worth counts.
	t.Run("one side that did everything is right", func(t *testing.T) {
		after := func(sides int, category string) *book {
			b := bookOf(t, carFund("fund", 500))
			bought := boughtOn("a", 200, 5)
			b.enter(5, bought, Refunds{})
			b.enter(6, bought, refundOf(bought, 80, 6))
			b.goals[0].Spent[0].Returned[0].Amount.Amount, b.goals[0].CurrentAmount.Amount = 50, 350
			had := b.side()
			b.goals = slices.Clone(b.goals)
			b.goals[0].Spent = slices.Clone(b.goals[0].Spent)
			b.goals[0].Spent[0].CategoryID = category
			b.mendWith(7, nil, slices.Repeat([]Side{had}, sides)...)
			return b
		}
		after(1, "").holds("one side", 350)
		after(1, "car").holds("one side, and two categories became one", 350)
		after(2, "").holds("two sides", 380)
	})
}

func TestLastDay(t *testing.T) {
	b := bookOf(t, carFund("fund", 500))
	if !LastDay(b.goals).IsZero() {
		t.Error("nothing happened yet")
	}
	bought := boughtOn("a", 200, 5)
	b.enter(5, bought, Refunds{})
	if got := LastDay(b.goals); !got.Equal(march(5)) {
		t.Errorf("the purchase was on %v", got)
	}
	b.enter(9, bought, refundOf(bought, 50, 8))
	b.goals[0].Moves = nil
	if got := LastDay(b.goals); !got.Equal(march(8)) {
		t.Errorf("the refund came on %v", got)
	}
}
