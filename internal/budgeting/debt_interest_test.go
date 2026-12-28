// SPDX-License-Identifier: MIT

package budgeting

import (
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
)

// Two bills of $300.00 and $200.00 pay one card. What a budget has in what was spent of its interest already is not in the
// bills again, whichever of them is paid, and what was bought with the card stays beside them.
func TestBillsForADebtCountLessTheInterestThatIsSpent(t *testing.T) {
	on := func(d int) time.Time { return time.Date(2026, 5, d, 0, 0, 0, 0, time.UTC) }
	usd := func(n int64) money.Money { return money.New(n, "USD") }
	known := Known{Accounts: []domain.Account{{ID: "chk", Type: domain.TypeChecking, Class: domain.ClassAsset, Currency: "USD"},
		{ID: "card", Name: "Card", Type: domain.TypeCreditCard, Class: domain.ClassLiability, Currency: "USD"}},
		Categories: []domain.Category{{ID: "debt", Name: "Debt"}, {ID: "costs", Name: "Interest and fees"}}}
	bill := func(id string, amount int64, day int) domain.Recurring {
		return domain.Recurring{ID: id, Label: id, CategoryID: "debt", PaysAccountID: "card", AccountID: "chk", Amount: usd(-amount), Cadence: domain.CadenceMonthly, NextDue: on(day)}
	}
	bills := []domain.Recurring{bill("small", 200_00, 9), bill("large", 300_00, 5)}
	row := func(category, payee string, amount int64) domain.Transaction {
		return domain.Transaction{ID: payee, AccountID: "card", CategoryID: category, Date: on(3), Payee: payee, Amount: usd(amount)}
	}
	paid := func(amount int64) domain.Transaction {
		return domain.Transaction{ID: "paid", AccountID: "chk", TransferAccountID: "card", Date: on(5), Amount: usd(-amount)}
	}
	back := row("debt", "Interest refund", 50_00)
	back.MoneyBack = true
	debts, costs := domain.Budget{ID: "debts", CategoryID: "debt"}, domain.Budget{ID: "costs", CategoryID: "costs"}
	for name, c := range map[string]struct {
		budgets        []domain.Budget
		posted         []domain.Transaction
		transfer, open int64
	}{
		"nothing is charged":                  {[]domain.Budget{debts}, nil, 0, 500_00},
		"it is charged":                       {[]domain.Budget{debts}, []domain.Transaction{row("debt", "Interest", -120_00)}, 0, 380_00},
		"a part was given back":               {[]domain.Budget{debts}, []domain.Transaction{row("debt", "Interest", -120_00), back}, 0, 430_00},
		"the bank calls it a finance charge":  {[]domain.Budget{debts}, []domain.Transaction{row("debt", "FINANCE CHARGE", -120_00)}, 0, 380_00},
		"something was bought":                {[]domain.Budget{debts}, []domain.Transaction{row("debt", "Shop", -120_00)}, 0, 500_00},
		"one bill is paid":                    {[]domain.Budget{debts}, []domain.Transaction{row("debt", "Interest", -120_00), paid(300_00)}, 180_00, 200_00},
		"a part of one is paid":               {[]domain.Budget{debts}, []domain.Transaction{row("debt", "Interest", -120_00), paid(100_00)}, 0, 380_00},
		"both are paid":                       {[]domain.Budget{debts}, []domain.Transaction{row("debt", "Interest", -120_00), paid(300_00), paid(200_00)}, 380_00, 0},
		"more than the bills is charged":      {[]domain.Budget{debts}, []domain.Transaction{row("debt", "Interest", -600_00)}, 0, 0},
		"another budget has it":               {[]domain.Budget{debts}, []domain.Transaction{row("costs", "Bank", -120_00)}, 0, 500_00},
		"both budgets together, by category":  {[]domain.Budget{debts, costs}, []domain.Transaction{row("costs", "Bank", -120_00), paid(300_00)}, 180_00, 200_00},
		"two budgets that count it both once": {[]domain.Budget{debts, debts}, []domain.Transaction{row("debt", "Interest", -120_00)}, 0, 380_00},
	} {
		got, err := CommittedTogether(c.budgets, bills, c.posted, known, usd(1_000_00), on(1), on(32), currency.Rates{Base: "USD"}, nil)
		if err != nil || got.PaidByTransfer.Amount != c.transfer || got.Required.Amount != c.open {
			t.Errorf("%s: %v by transfer and %v open, want %d and %d: %v", name, got.PaidByTransfer, got.Required, c.transfer, c.open, err)
		}
		if len(c.budgets) > 1 {
			continue
		}
		one, err := CommittedWithAccounts(c.budgets[0], bills, c.posted, known, usd(1_000_00), on(1), on(32), currency.Rates{Base: "USD"}, nil)
		if err != nil || one.PaidByTransfer != got.PaidByTransfer || one.Required != got.Required {
			t.Errorf("%s: alone it has %v by transfer and %v open: %v", name, one.PaidByTransfer, one.Required, err)
		}
		if gone, err := AlsoGone(c.budgets[0], bills, c.posted, known, on(1), on(32), on(20), "USD", currency.Rates{Base: "USD"}); err != nil || gone.Amount != c.transfer {
			t.Errorf("%s: %v is gone besides what was spent: %v", name, gone, err)
		}
	}
}
