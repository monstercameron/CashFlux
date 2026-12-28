// SPDX-License-Identifier: MIT

package apphost

import (
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/goals"
	"github.com/monstercameron/CashFlux/internal/kernel/planning"
	"github.com/monstercameron/CashFlux/internal/kernelread/saving"
	"github.com/monstercameron/CashFlux/internal/store"
)

// $5,000.00 come in each month, $2,000.00 are spent in a shop, and a goal pays off a card that nobody buys with. Its bank
// charges interest, which is entered on the card and is spending. What the goal asks for pays that interest too, so it
// costs once: a later month keeps $3,000.00 less what the goal asks for.
func TestWhatAGoalsCardCostsCountsOnce(t *testing.T) {
	for name, c := range map[string]struct {
		apr           float64
		least, bought int64
		// beside is the interest that goes on beside what the goal asks for, because nobody saved the rate of the card.
		beside int64
	}{
		"no interest":           {apr: 0},
		"no rate is saved":      {apr: 0, beside: 120_00},
		"interest":              {apr: 24},
		"a least payment":       {apr: 24, least: 100_00},
		"it buys something too": {apr: 24, bought: 150_00},
	} {
		t.Run(name, func(t *testing.T) {
			card := domain.Account{ID: "card", Name: "Card", OwnerID: domain.GroupOwnerID, Class: domain.ClassLiability, Type: domain.TypeCreditCard, Currency: "USD",
				OpeningBalance: dollars(-6_000_00), InterestRateAPR: &c.apr, DueDayOfMonth: 5, MinPayment: dollars(c.least)}
			if c.beside > 0 {
				card.InterestRateAPR = nil
			}
			set := store.Dataset{Accounts: []domain.Account{checkingOf(), card}, Categories: []domain.Category{{ID: "pay", Name: "Pay", Kind: domain.KindIncome}}}
			for m := time.January; m <= time.April; m++ {
				set.Transactions = append(set.Transactions,
					domain.Transaction{ID: "in" + m.String(), AccountID: "chk", CategoryID: "pay", Date: onDay(2026, m, 1), Amount: dollars(5_000_00), Payee: "Work"},
					domain.Transaction{ID: "out" + m.String(), AccountID: "chk", CategoryID: "shop", Date: onDay(2026, m, 2), Amount: dollars(-2_000_00 + c.bought), Payee: "Shop"})
				if c.bought > 0 {
					set.Transactions = append(set.Transactions,
						domain.Transaction{ID: "buy" + m.String(), AccountID: "card", CategoryID: "shop", Date: onDay(2026, m, 3), Amount: dollars(-c.bought), Payee: "Shop"})
				}
				if (c.apr > 0 || c.beside > 0) && m < time.April {
					set.Transactions = append(set.Transactions,
						domain.Transaction{ID: "interest" + m.String(), AccountID: "card", CategoryID: "shop", Date: onDay(2026, m, 4), Amount: dollars(-120_00), Payee: "Interest"})
				}
			}
			h := newDebtHome(t, onDay(2026, 1, 3), set)
			target := dollars(6_000_00)
			_, err := h.h.Goals.Add(t.Context(), goals.Draft{ID: "g", Name: "Card gone", Measure: goals.Money, Currency: "USD", Target: &target, AccountID: "card", Day: onDay(2027, 12, 31), OwnerID: goals.Shared})
			h.must(err)
			pays := int64(0)
			for m := time.January; m <= time.April; m++ {
				h.on(onDay(2026, m, 5))
				goal, err := h.h.Goals.Goal(t.Context(), "g")
				h.must(err)
				pays = goal.Monthly.Amount
				h.send("chk", "card", dollars(pays), onDay(2026, m, 5))
			}
			h.on(onDay(2026, 4, 6))
			answer, err := h.h.Planning.Purchase(t.Context(), planning.PurchaseTry{Price: "1", Month: onDay(2026, 10, 1)})
			h.must(err)
			have := int64(0)
			for _, line := range answer.Lines {
				if line.Kind == planning.LineHave {
					have = line.Amount.Amount
				}
			}
			if want := answer.Free.Amount.Amount + 6*(3_000_00-c.beside-pays); have < want-12 || have > want+12 {
				t.Errorf("in October there is %d, want %d: %+v", have, want, answer.Lines)
			}
			book, err := kernel.Query(t.Context(), h.h.Kernel, func(r kernel.Reader) (saving.Book, error) { return saving.Read(r, h.now) })
			h.must(err)
			if want := 3_000_00 - c.least - c.beside; book.Left == nil || book.Left.Amount < want-1 || book.Left.Amount > want+1 {
				t.Errorf("%v is left for goals, want %d", book.Left, want)
			}
		})
	}
}
