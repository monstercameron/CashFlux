// SPDX-License-Identifier: MIT

package workflows

import (
	"reflect"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/settings"
)

// The page with the automations worked out every figure of the household at each visit, only to know their names.
func TestTheNamesOfFiguresAreKeptUntilSomethingChanges(t *testing.T) {
	f := kerneltest.New(t, func(c *kernel.Config) { c.VerifyReads = true })
	now := time.Date(2026, 6, 18, 12, 0, 0, 0, time.UTC)
	f.Clock.Set(now)
	f.Store.Write(t, "settings", "app", settings.Settings{BaseCurrency: "USD"})
	usd := func(minor int64) money.Money { return money.New(minor, "USD") }
	kerneltest.Seed(t, f, kernel.Accounts,
		domain.Account{ID: "checking", Name: "Checking", Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "USD", OpeningBalance: usd(5000_00)},
		domain.Account{ID: "card", Name: "Card", Class: domain.ClassLiability, Type: domain.TypeCreditCard, Currency: "USD", OpeningBalance: usd(-1200_00), MinPayment: usd(50_00), DueDayOfMonth: 15})
	kerneltest.Seed(t, f, kernel.Recurring, domain.Recurring{ID: "pay", Label: "Card", AccountID: "checking", Amount: usd(-50_00), Cadence: domain.CadenceMonthly, NextDue: time.Date(2026, 6, 15, 0, 0, 0, 0, time.UTC), Autopost: true})
	ask := func() (names, kernel.CheckedCall) {
		t.Helper()
		got, calls, err := kernel.CheckCachedDeps(t.Context(), f.Kernel, func(r kernel.Reader) (names, error) { return readNames(r, now) })
		if err != nil {
			t.Fatal(err)
		}
		fresh, err := kernel.Query(t.Context(), f.Kernel, func(r kernel.Reader) (names, error) { return findNames(r, now) })
		if err != nil || !reflect.DeepEqual(got, fresh) {
			t.Fatalf("the kept names are not those of now (%v):\n%v\n%v", err, got, fresh)
		}
		for _, call := range calls {
			if call.Name == "workflows.names" {
				return got, call
			}
		}
		t.Fatalf("workflows.names is not kept: %+v", calls)
		return names{}, kernel.CheckedCall{}
	}
	first, call := ask()
	if call.Hit || !first.figures["net_worth"] {
		t.Fatalf("the first answer: kept %v, net worth %v", call.Hit, first.figures["net_worth"])
	}
	had := len(first.general)
	clear(first.general)
	if _, call := ask(); !call.Hit {
		t.Error("the second visit works them out again")
	}
	// A rate that is missing takes the value of a figure away, and a budget brings names of its own.
	kerneltest.Seed(t, f, kernel.Accounts, domain.Account{ID: "euro", Name: "Euro", Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "EUR", OpeningBalance: money.New(10_00, "EUR")})
	if _, call := ask(); call.Hit {
		t.Error("a new account does not count")
	}
	kerneltest.Seed(t, f, kernel.Budgets, domain.Budget{ID: "food", Name: "Food", CategoryID: "food", Period: domain.PeriodMonthly, Limit: usd(400_00)})
	if after, call := ask(); call.Hit || len(after.general) <= had {
		t.Errorf("a new budget: kept %v, %d names", call.Hit, len(after.general))
	}
}
