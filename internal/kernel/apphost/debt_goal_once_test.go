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

// $5,000.00 come in each month, $2,000.00 are spent in a shop, and a goal pays off a loan of $30,000.00: what it asks for is
// paid each month, with the interest, taxes and insurance in it. The app books those as spending too, and still they are paid
// once. So a later month keeps $3,000.00 less what the goal asks for, and $3,000.00 less the bill are left for goals, whatever
// payment is saved for the loan.
func TestWhatAGoalsLoanCostsCountsOnce(t *testing.T) {
	for name, c := range map[string]struct {
		apr          float64
		saved, taxes int64
	}{
		"no interest, no payment saved":     {0, 0, 0},
		"a payment is saved":                {6, 500_00, 0},
		"no payment is saved":               {6, 0, 0},
		"the payment is below the interest": {6, 100_00, 0},
		"taxes in the payment":              {6, 500_00, 200_00},
		"it covers little but the taxes":    {6, 210_00, 200_00},
	} {
		t.Run(name, func(t *testing.T) {
			loan := carLoan("car", 30_000_00, c.saved, c.apr, 5)
			if c.taxes > 0 {
				taxes := dollars(c.taxes)
				loan.PaymentIncludes = &taxes
			}
			set := store.Dataset{Accounts: []domain.Account{checkingOf(), loan}, Categories: []domain.Category{{ID: "pay", Name: "Pay", Kind: domain.KindIncome}}}
			for m := time.January; m <= time.April; m++ {
				set.Transactions = append(set.Transactions,
					domain.Transaction{ID: "in" + m.String(), AccountID: "chk", CategoryID: "pay", Date: onDay(2026, m, 1), Amount: dollars(5_000_00), Payee: "Work"},
					domain.Transaction{ID: "out" + m.String(), AccountID: "chk", CategoryID: "shop", Date: onDay(2026, m, 2), Amount: dollars(-2_000_00), Payee: "Shop"})
			}
			h := newDebtHome(t, onDay(2026, 1, 3), set)
			target := dollars(30_000_00)
			_, err := h.h.Goals.Add(t.Context(), goals.Draft{ID: "g", Name: "Car gone", Measure: goals.Money, Currency: "USD", Target: &target, AccountID: "car", Day: onDay(2027, 12, 31), OwnerID: goals.Shared})
			h.must(err)
			pays := int64(0)
			for m := time.January; m <= time.April; m++ {
				h.on(onDay(2026, m, 5))
				goal, err := h.h.Goals.Goal(t.Context(), "g")
				h.must(err)
				pays = goal.Monthly.Amount
				h.send("chk", "car", dollars(pays), onDay(2026, m, 5))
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
			// Averages of three months are rounded to the cent, and so is what the goal asks for.
			if want := answer.Free.Amount.Amount + 6*(3_000_00-pays); have < want-12 || have > want+12 {
				t.Errorf("in October there is %d, want %d: %+v", have, want, answer.Lines)
			}
			book, err := kernel.Query(t.Context(), h.h.Kernel, func(r kernel.Reader) (saving.Book, error) { return saving.Read(r, h.now) })
			h.must(err)
			if want := 3_000_00 - c.saved; book.Left == nil || book.Left.Amount < want-1 || book.Left.Amount > want+1 {
				t.Errorf("%v is left for goals, want %d", book.Left, want)
			}
		})
	}
}
