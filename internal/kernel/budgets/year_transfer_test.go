// SPDX-License-Identifier: MIT

package budgets_test

import (
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
)

// Transportation allows $1,300. In November the car payments of $1,100 went out by transfer and $250 was spent
// on fuel, so it was $50 over. The year said that $250 was spent and that nothing was over.
func TestAYearCountsBillsPaidByTransfer(t *testing.T) {
	day := func(m time.Month, d int) time.Time { return time.Date(2026, m, d, 0, 0, 0, 0, time.UTC) }
	paid := func(id, name, to string, amount int64) []domain.Transaction {
		return []domain.Transaction{
			{ID: id, AccountID: "chk", TransferAccountID: to, Date: day(time.November, 16), Desc: name, Payee: name, Amount: usd(-amount)},
			{ID: id + "-in", AccountID: to, TransferAccountID: "chk", Date: day(time.November, 16), Desc: name, Payee: name, Amount: usd(amount)},
		}
	}
	transactions := append(paid("m", "Car payment (Marcus)", "car-m", 62000), paid("p", "Car payment (Priya)", "car-p", 48000)...)
	transactions = append(transactions, domain.Transaction{ID: "fuel", AccountID: "chk", CategoryID: "cat-transport", Date: day(time.November, 20), Amount: usd(-25000)})
	// The records have November from its first day on.
	transactions = append(transactions, domain.Transaction{ID: "pay", AccountID: "chk", Date: day(time.November, 1), Amount: usd(300000)})
	f, api := seedCarPaymentHousehold(t, transactions)
	// A second budget for the loans alone: the sum of all budgets counts the payments once.
	kerneltest.Seed(t, f, kernel.Budgets, domain.Budget{ID: "bud-loans", Name: "Loans", Scope: domain.ScopeShared, OwnerID: domain.GroupOwnerID,
		CategoryID: "cat-autoloan", Period: domain.PeriodMonthly, Limit: usd(110000), EffectiveFrom: day(time.November, 1)})

	year, err := api.Year(t.Context(), 2026, "")
	if err != nil {
		t.Fatal(err)
	}
	for _, line := range year.Budgets {
		november := line.Months[time.November-1]
		switch line.ID {
		case "bud-transport":
			if november.Spent != usd(135000) || !november.Over || november.By != usd(5000) || line.Spent != usd(135000) {
				t.Errorf("Transportation in November: %+v, in the year %v, want $1,350 spent and $50 over", november, line.Spent)
			}
		case "bud-loans":
			if november.Spent != usd(110000) || november.Over {
				t.Errorf("Loans in November: %+v, want $1,100 spent and not over", november)
			}
		}
	}
	if got := year.Months[time.November-1].Spent; got != usd(135000) || year.Spent != usd(135000) {
		t.Errorf("all budgets in November: %v, in the year %v, want $1,350", got, year.Spent)
	}
	why, err := api.Why(t.Context(), "bud-transport", day(time.December, 26))
	if err != nil {
		t.Fatal(err)
	}
	if len(why.Earlier) == 0 || why.Earlier[0].Spent != usd(135000) {
		t.Errorf("the budget's own page says %+v for November, want $1,350 like the year", why.Earlier)
	}
}
