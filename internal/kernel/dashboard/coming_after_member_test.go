// SPDX-License-Identifier: MIT

package dashboard_test

import (
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/dashboard"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/money"
)

// What comes after this month is told unless income arrives before it. In the view of a member only income of
// that member counts, and of several bills on the first day the largest is named.
func TestWhatComesAfterForAMemberCountsTheirIncome(t *testing.T) {
	for name, c := range map[string]struct {
		paidTo, member string
		told           bool
	}{
		"their own income":           {"anas", "ana", false},
		"income of somebody else":    {"bens", "ana", true},
		"income of the household":    {"bens", "", false},
		"income that names no place": {"", "ana", false},
	} {
		t.Run(name, func(t *testing.T) {
			f := kerneltest.New(t)
			f.Clock.Set(time.Date(2026, time.March, 28, 12, 0, 0, 0, time.UTC))
			april := func(day int) time.Time { return time.Date(2026, time.April, day, 0, 0, 0, 0, time.UTC) }
			usd := func(minor int64) money.Money { return money.New(minor, "USD") }
			kerneltest.Seed(t, f, kernel.Members, domain.Member{ID: "ana", Name: "Ana"}, domain.Member{ID: "ben", Name: "Ben"})
			for id, owner := range map[string]string{"anas": "ana", "bens": "ben"} {
				kerneltest.Seed(t, f, kernel.Accounts, domain.Account{ID: id, Name: id, OwnerID: owner, Scope: domain.ScopeIndividual, Class: domain.ClassAsset,
					Type: domain.TypeChecking, Currency: "USD", OpeningBalance: usd(3_000_00)})
			}
			kerneltest.Seed(t, f, kernel.Recurring,
				domain.Recurring{ID: "small", Label: "Phone", Amount: usd(-50_00), Cadence: domain.CadenceMonthly, NextDue: april(3), AccountID: "anas"},
				domain.Recurring{ID: "large", Label: "Rent", Amount: usd(-120_00), Cadence: domain.CadenceMonthly, NextDue: april(3), AccountID: "anas"},
				domain.Recurring{ID: "wages", Label: "Wages", Amount: usd(900_00), Cadence: domain.CadenceMonthly, NextDue: april(1), AccountID: c.paidTo})
			page, err := dashboard.New(f.Kernel).Page(t.Context(), dashboard.View{MemberID: c.member})
			if err != nil {
				t.Fatal(err)
			}
			after := page.Spendable.After
			if (after != nil) != c.told {
				t.Fatalf("what comes after is %+v", after)
			}
			if c.told && (after.Count != 2 || after.Total.Amount != usd(170_00) || after.First.Name != "Rent") {
				t.Errorf("got %+v", after)
			}
		})
	}
}
