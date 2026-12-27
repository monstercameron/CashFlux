// SPDX-License-Identifier: MIT

package budgets_test

import (
	"reflect"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/budgets"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/settings"
)

// Everyday spending, a bill and a yearly cost in francs, without an exchange rate and without a budget for any
// of them. The answer, the everyday amount and each row name the francs. A rate brings them all in.
func TestFlexNamesWhatHasNoRate(t *testing.T) {
	f, api := small(t)
	class := func(id string, c domain.CategoryClass) domain.Category {
		return domain.Category{ID: id, Name: id, Kind: domain.KindExpense, CategoryClass: c}
	}
	kerneltest.Seed(t, f, kernel.Categories, class("dining", domain.ClassFlex), class("rent", domain.ClassFixed), class("tax", domain.ClassNonMonthly))
	kerneltest.Seed(t, f, kernel.Accounts, domain.Account{ID: "swiss", Name: "Swiss", Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "CHF", OwnerID: budgets.Shared})
	francs := func(id, category string) domain.Transaction {
		out := spend(id, category, date(time.March, 5), 100)
		out.AccountID, out.Amount.Currency = "swiss", "CHF"
		return out
	}
	kerneltest.Seed(t, f, kernel.Transactions, francs("meal", "dining"), spend("lunch", "dining", date(time.March, 6), 2000))
	bill := func(id string, cadence domain.RecurringCadence, due time.Time) domain.Recurring {
		return domain.Recurring{ID: id, Label: id, AccountID: "swiss", CategoryID: id, Amount: money.New(-1200, "CHF"), Cadence: cadence, NextDue: due, SmoothIntoBudgets: cadence == domain.CadenceYearly}
	}
	kerneltest.Seed(t, f, kernel.Recurring, bill("rent", domain.CadenceMonthly, date(time.March, 25)), bill("tax", domain.CadenceYearly, date(time.December, 1)))
	change(t, f, func(s *settings.Settings) { s.FlexBudget = 90000 })
	if _, err := api.SetMethod(t.Context(), budgets.Flex); err != nil {
		t.Fatal(err)
	}
	got := page(t, api, monthView(time.March, ""))
	chf := []string{"CHF"}
	named := map[string][]string{"answer": got.Opening.Amount.Missing, "everyday": got.Pool.Missing, "dining": got.Pool.Everyday[0].Missing, "rent": got.Pool.Fixed[0].Missing, "tax": got.Pool.SetAside[0].Missing}
	for name, missing := range named {
		if !reflect.DeepEqual(missing, chf) {
			t.Errorf("%s names %v, want the francs", name, missing)
		}
	}
	if got.Pool.Spent != usd(2000) || got.Pool.Left != usd(88000) {
		t.Errorf("spent %v, left %v", got.Pool.Spent, got.Pool.Left)
	}
	change(t, f, func(s *settings.Settings) { s.FXRates = currency.Quotes(map[string]float64{"CHF": 1}) })
	got = page(t, api, monthView(time.March, ""))
	if got.Pool.Spent != usd(2100) || !got.Opening.Amount.Complete() || got.Pool.Fixed[0].Expected != usd(1200) || got.Pool.SetAside[0].Monthly != usd(100) || got.Pool.Fixed[0].Missing != nil {
		t.Errorf("with a rate: %+v", got.Pool)
	}
}
