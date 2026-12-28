// SPDX-License-Identifier: MIT

package goals

import (
	"errors"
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
