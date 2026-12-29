// SPDX-License-Identifier: MIT

package apphost

import (
	"fmt"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel/budgets"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/store"
)

// fiveYears is a household with 10,000 entries, most of them on a card. The card and a loan charge interest every month, both have a
// bill, and the loan is on hold for two years in the middle. The budget carries what is left from period to period.
func fiveYears(b *testing.B, length domain.Period) *debtHome {
	from := onDay(2022, 1, 1)
	debts := []domain.Account{{ID: "card", Name: "Card", Type: domain.TypeCreditCard}, {ID: "loan", Name: "Loan", Type: domain.TypeLoan}}
	set := store.Dataset{Accounts: []domain.Account{checkingOf()}, Categories: []domain.Category{{ID: "debt", Name: "Debt", Kind: domain.KindExpense}},
		Budgets: []domain.Budget{{ID: "b", Name: "Debt", CategoryID: "debt", OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared, Period: length, Limit: dollars(1_000_00), Rollover: true, RolloverStart: from, EffectiveFrom: from}}}
	for _, debt := range debts {
		debt.OwnerID, debt.Class, debt.Currency, debt.OpeningBalance = domain.GroupOwnerID, domain.ClassLiability, "USD", dollars(-50_000_00)
		set.Accounts = append(set.Accounts, debt)
		bill := monthlyBill(debt.ID+"bill", 400_00, onDay(2022, 1, 5))
		bill.PaysAccountID, bill.CategoryID = debt.ID, "debt"
		set.Recurring = append(set.Recurring, bill)
	}
	add := func(t domain.Transaction) {
		t.ID, t.Cleared = fmt.Sprint("t", len(set.Transactions)), true
		if t.Payee == "" {
			t.Payee = t.Desc
		}
		set.Transactions = append(set.Transactions, t)
	}
	for m := range 60 {
		for _, debt := range debts {
			add(domain.Transaction{AccountID: debt.ID, CategoryID: "debt", Desc: "Interest", Date: onDay(2022, time.Month(m+1), 3), Amount: dollars(-120_00)})
			if debt.ID == "card" || m < 18 || m > 42 {
				add(domain.Transaction{AccountID: "chk", TransferAccountID: debt.ID, Desc: "Payment", Date: onDay(2022, time.Month(m+1), 5), Amount: dollars(-400_00)})
				add(domain.Transaction{AccountID: debt.ID, TransferAccountID: "chk", Desc: "Payment", Date: onDay(2022, time.Month(m+1), 5), Amount: dollars(400_00)})
			}
		}
	}
	for i := 0; len(set.Transactions) < 10_000; i++ {
		add(domain.Transaction{AccountID: []string{"card", "card", "chk"}[i%3], CategoryID: "shop", Desc: "Shop", Date: from.AddDate(0, 0, i%1800), Amount: dollars(-5_00)})
	}
	set.Settings.BaseCurrency, set.Settings.FXRates = "USD", map[string]money.Rate{}
	return newDebtHome(b, onDay(2026, 12, 20), set)
}

// BenchmarkInterestOverFiveYears is how long Budgets takes for the days of a period, and for a year.
func BenchmarkInterestOverFiveYears(b *testing.B) {
	for name, length := range map[string]domain.Period{"weekly": domain.PeriodWeekly, "monthly": domain.PeriodMonthly} {
		c := fiveYears(b, length)
		for days, view := range map[string]budgets.View{"month": {From: onDay(2026, 12, 1), To: onDay(2027, 1, 1)}, "year": {From: onDay(2026, 1, 1), To: onDay(2027, 1, 1)}} {
			b.Run(name+"/"+days, func(b *testing.B) {
				for i := range b.N {
					// Another entry each time, so that nothing is remembered from the page before.
					c.must(c.app.PutTransaction(domain.Transaction{ID: "new", AccountID: "chk", CategoryID: "shop", Payee: "Shop", Desc: "Shop", Date: c.now, Amount: dollars(-int64(i + 1))}))
					page, err := c.h.Budgets.Page(b.Context(), view)
					c.must(err)
					if len(page.Budgets) != 1 {
						b.Fatal("the budget is not there")
					}
				}
			})
		}
	}
}
