// SPDX-License-Identifier: MIT

package transactions_test

import (
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/kernel/transactions"
	"github.com/monstercameron/CashFlux/internal/money"
)

// refunded is a household with a coat for 241.23 and 423.98 back for it, and correct gives one of them another amount.
func refunded(t *testing.T, kept money.Money) (f *kerneltest.Fixture, back func() int64, correct func(id string, minor int64) kernel.Receipt) {
	t.Helper()
	f, api := linkable(t)
	kerneltest.Seed(t, f, kernel.Transactions, spent("coat", "Coats", "fun", day(3), 241_23), spent("coat-back", "Coats", "pay", day(15), -423_98))
	link := domain.RefundLink("coat", "coat-back", day(15))
	link.Amount = kept
	kerneltest.Seed(t, f, kernel.TxnLinks, link)
	back = func() int64 {
		t.Helper()
		seen := details(t, api, "coat")
		if len(seen.Belongs) != 1 || *seen.Belongs[0].Amount != *seen.Back {
			t.Fatalf("the link says %+v and the purchase %v", seen.Belongs, seen.Back)
		}
		shop := page(t, api, transactions.View{Shop: "Coats"}).Answer
		bought, came := record(t, f, kernel.Transactions, "coat").Amount.Amount, record(t, f, kernel.Transactions, "coat-back").Amount.Amount
		const other = 60_00 // money back that nobody has linked
		same(t, "the figures of the page", shop.In.Amount.Amount+shop.Back.Amount.Amount-shop.Spent.Amount.Amount, bought+came+other)
		return seen.Back.Amount
	}
	correct = func(id string, minor int64) kernel.Receipt {
		t.Helper()
		change := form(t, api, id)
		amount := usd(minor)
		change.Amount = &amount
		return done(t)(api.Edit(t.Context(), change.Edit))
	}
	return f, back, correct
}

// TestARefundFollowsItsPayments: what a refund takes off a purchase is the smaller of the two payments as they are now,
// also in a link of an earlier version that kept the amount.
func TestARefundFollowsItsPayments(t *testing.T) {
	for name, kept := range map[string]money.Money{"worked out": {}, "kept by an earlier version": usd(241_23)} {
		t.Run(name, func(t *testing.T) {
			_, back, correct := refunded(t, kept)
			same(t, "at first", back(), int64(241_23))
			correct("coat-back", 160_82)
			same(t, "less came back", back(), int64(160_82))
			correct("coat", 500_00)
			correct("coat-back", 423_98)
			same(t, "the purchase was more", back(), int64(423_98))
		})
	}
	t.Run("undone", func(t *testing.T) {
		f, back, correct := refunded(t, usd(241_23))
		if _, err := f.Undo(t.Context(), correct("coat-back", 160_82)); err != nil {
			t.Fatal(err)
		}
		same(t, "as before", []any{back(), record(t, f, kernel.TxnLinks, "refund-coat-back").Amount}, []any{int64(241_23), usd(241_23)})
	})
}

// TestATypedRefundStays: a person said how much of the money was for the purchase.
func TestATypedRefundStays(t *testing.T) {
	f, back, correct := refunded(t, usd(100_00))
	correct("coat-back", 160_82)
	correct("coat", 500_00)
	same(t, "as typed", []any{back(), record(t, f, kernel.TxnLinks, "refund-coat-back").Amount}, []any{int64(100_00), usd(100_00)})
	correct("coat-back", 60_00)
	same(t, "never more than came", back(), int64(60_00))
}

// TestSeveralRefundsShareThePurchase: the first link comes first, whatever its id, and a later one gets what is left.
func TestSeveralRefundsShareThePurchase(t *testing.T) {
	f, api := linkable(t) // 90 for the coat, 50 and 60 came back
	first := domain.RefundLink("coat", "coat-back-2", day(16))
	second := domain.RefundLink("coat", "coat-back", day(16).Add(time.Hour))
	second.Amount = usd(30_00) // as an earlier version kept it
	kerneltest.Seed(t, f, kernel.TxnLinks, first, second)
	net := func() (out []int64) {
		for _, id := range []string{"coat-back-2", "coat-back"} {
			out = append(out, details(t, api, id).Belongs[0].Amount.Amount)
		}
		return out
	}
	same(t, "shared", net(), []int64{60_00, 30_00})
	done(t)(api.Unlink(t.Context(), transactions.Link{Transaction: refs(t, api, "coat")[0], Kind: transactions.LinkRefund, RecordID: "coat-back-2"}))
	same(t, "all of the other one", details(t, api, "coat-back").Belongs[0].Amount.Amount, int64(50_00))
}
