// SPDX-License-Identifier: MIT

package engineenv

import (
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
)

// debtData is a household with a card that is overpaid by $20 and a card with $300 owed, both with
// a limit of $1,000, stored with the given sign for what is owed.
func debtData(sign domain.LiabilitySign) Data {
	owed := int64(1)
	if sign == domain.LiabilityNegativeOwed {
		owed = -1
	}
	card := func(id, name string, balance int64) domain.Account {
		return domain.Account{
			ID: id, Name: name, Type: domain.TypeCreditCard, Class: domain.ClassLiability, Currency: "USD",
			OpeningBalance: money.New(owed*balance, "USD"), LiabilitySign: sign, CreditLimit: money.New(100000, "USD"),
		}
	}
	now := time.Date(2026, 6, 21, 0, 0, 0, 0, time.UTC)
	return Data{
		Accounts: []domain.Account{card("a", "Overpaid", -2000), card("b", "Visa", 30000)},
		Groups:   []AccountGroupDef{{Name: "Cards", AccountIDs: []string{"a", "b"}}},
		Rates:    currency.Rates{Base: "USD"}, Now: now,
		PeriodStart: time.Date(2026, 6, 1, 0, 0, 0, 0, time.UTC), PeriodEnd: time.Date(2026, 7, 1, 0, 0, 0, 0, time.UTC),
	}
}

// TestAnOverpaidCardIsNoDebt (#672) checks that money the bank owes the household is not counted as
// money the household owes, whichever sign the debt is stored with.
func TestAnOverpaidCardIsNoDebt(t *testing.T) {
	for _, sign := range []domain.LiabilitySign{domain.LiabilityPositiveOwed, domain.LiabilityNegativeOwed} {
		vars := Vars(debtData(sign))
		for name, want := range map[string]float64{
			"net_worth": -280, "group_cards_total": -280, "revolving_balance": 300,
			"debt_overpaid_balance": 0, "debt_overpaid_available": 1000, "debt_overpaid_utilization": 0,
			"debt_visa_balance": 300, "debt_visa_available": 700, "debt_visa_utilization": 30,
		} {
			if got, ok := vars[name]; !ok || got != want {
				t.Errorf("%s: %s = %v (%v), want %v", sign, name, got, ok, want)
			}
		}
	}
}

// TestDaysLeftAreCalendarDays (#672) checks that the evening does not shorten a month for somebody
// west of Greenwich: a period ends at midnight UTC, and today is a day where the person is.
func TestDaysLeftAreCalendarDays(t *testing.T) {
	west, east := time.FixedZone("west", -4*3600), time.FixedZone("east", 9*3600)
	for _, c := range []struct {
		now  time.Time
		want float64
	}{
		{time.Date(2026, 6, 29, 9, 0, 0, 0, west), 2},
		{time.Date(2026, 6, 29, 21, 0, 0, 0, west), 2},
		{time.Date(2026, 6, 30, 23, 30, 0, 0, west), 1},
		{time.Date(2026, 6, 30, 1, 0, 0, 0, east), 1},
		{time.Date(2026, 7, 1, 1, 0, 0, 0, east), 0},
		{time.Date(2026, 7, 5, 0, 0, 0, 0, time.UTC), 0},
	} {
		vars := Vars(Data{
			Rates: currency.Rates{Base: "USD"}, Now: c.now,
			PeriodStart: time.Date(2026, 6, 1, 0, 0, 0, 0, time.UTC), PeriodEnd: time.Date(2026, 7, 1, 0, 0, 0, 0, time.UTC),
		})
		if got := vars["days_left"]; got != c.want {
			t.Errorf("%s: days_left = %v, want %v", c.now.Format(time.RFC3339), got, c.want)
		}
	}
}

// TestBudgetsLeftAreInOneCurrency (#672) checks that what is left of budgets in two currencies is
// added up in the main one, and is not stated when a rate is missing.
func TestBudgetsLeftAreInOneCurrency(t *testing.T) {
	budget := func(id, code string, limit int64) domain.Budget {
		return domain.Budget{ID: id, Name: id, CategoryID: id, Period: domain.PeriodMonthly, Limit: money.New(limit, code)}
	}
	d := Data{
		Budgets:     []domain.Budget{budget("food", "USD", 10000), budget("trip", "JPY", 30000)},
		Rates:       currency.Rates{Base: "USD", Rates: currency.Quotes(map[string]float64{"JPY": 0.007})},
		Now:         time.Date(2026, 6, 21, 0, 0, 0, 0, time.UTC),
		PeriodStart: time.Date(2026, 6, 1, 0, 0, 0, 0, time.UTC), PeriodEnd: time.Date(2026, 7, 1, 0, 0, 0, 0, time.UTC),
	}
	vars := Vars(d)
	if got := vars["remaining_discretionary"]; got != 310 {
		t.Errorf("remaining_discretionary = %v, want 100 + 210", got)
	}
	if got := vars["daily_allowance"]; got != 31 {
		t.Errorf("daily_allowance = %v, want 31", got)
	}
	d.Rates.Rates = nil
	for _, name := range []string{"remaining_discretionary", "daily_allowance"} {
		if got, ok := Vars(d)[name]; ok {
			t.Errorf("%s = %v without a rate for the yen", name, got)
		}
	}
}
