// SPDX-License-Identifier: MIT

package apphost_test

import (
	"slices"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel/accounts"
	"github.com/monstercameron/CashFlux/internal/kernel/categories"
	"github.com/monstercameron/CashFlux/internal/kernel/dashboard"
	"github.com/monstercameron/CashFlux/internal/kernel/planning"
	"github.com/monstercameron/CashFlux/internal/kernel/recurring"
	"github.com/monstercameron/CashFlux/internal/kernel/settings"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/widgetcfg"
)

// homeForecast returns Home and its forecast, for everybody or for one member.
func (e *c52Env) homeForecast(member string) (dashboard.Page, dashboard.Forecast) {
	e.t.Helper()
	page, err := e.host.Dashboard.Page(e.ctx, dashboard.View{MemberID: member, Tiles: map[string]widgetcfg.Config{dashboard.TileForecast: {}, dashboard.TileBills: {}}})
	if err != nil {
		e.t.Fatalf("Dashboard.Page: %v", err)
	}
	return page, *page.Tiles.Forecast
}

func (e *c52Env) cash30() planning.Cash {
	e.t.Helper()
	cash, err := e.host.Planning.Cash(e.ctx, 30)
	if err != nil {
		e.t.Fatalf("Planning.Cash: %v", err)
	}
	return cash
}

// A transfer between two cash accounts leaves the cash as it is only when both sides come to the same.
func TestForecastCountsWhatATransferBetweenCurrenciesChanges(t *testing.T) {
	march := func(d int) time.Time { return c52Day(2026, 3, d) }
	for name, c := range map[string]struct {
		rate     string // of the second account's currency
		code     string
		received int64
		end      int64
		missing  []string
	}{
		"no rate":                  {code: "CHF", received: 900_00, end: 1000_00, missing: []string{"CHF"}},
		"another rate than ours":   {rate: "1.1", code: "EUR", received: 800_00, end: 1880_00},
		"the same as ours":         {rate: "1.25", code: "EUR", received: 800_00, end: 2000_00},
		"more than ours":           {rate: "1.5", code: "EUR", received: 800_00, end: 2200_00},
		"the same currency, whole": {code: "USD", received: 1000_00, end: 2000_00},
	} {
		t.Run(name, func(t *testing.T) {
			e := newC52Env(t, time.Date(2026, 3, 15, 12, 0, 0, 0, time.UTC))
			if c.rate != "" {
				if _, err := e.host.Settings.SetRate(e.ctx, settings.RateEdit{RateDraft: settings.RateDraft{Code: c.code, Worth: c.rate, Day: march(15)}}); err != nil {
					t.Fatal(err)
				}
			}
			e.addAccount("a-usd", "Checking", domain.TypeChecking, "USD", 2000_00, domain.GroupOwnerID, false)
			e.addAccount("a-other", "Other", domain.TypeChecking, c.code, 0, domain.GroupOwnerID, false)
			got := accounts.Transfer{ID: "tr", FromAccountID: "a-usd", ToAccountID: "a-other", Amount: money.New(1000_00, "USD"), Day: march(25), Description: "Move"}
			if c.code != "USD" {
				got.Received = c52Money(c.received, c.code)
			}
			if _, err := e.host.Accounts.Transfer(e.ctx, got); err != nil {
				t.Fatal(err)
			}
			_, home := e.homeForecast("")
			cash := e.cash30()
			if home.In30.Amount.Amount != c.end || !slices.Equal(home.In30.Missing, c.missing) {
				t.Errorf("Home says %v without %v in 30 days, want %d without %v", home.In30.Amount, home.In30.Missing, c.end, c.missing)
			}
			end := cash.End
			if cash.State == planning.CashNothingDue {
				end = cash.Start.Amount
			}
			if end != home.In30.Amount || !slices.Equal(cash.Missing, c.missing) {
				t.Errorf("Planning says %s %v without %v, Home %v", cash.State, end, cash.Missing, home.In30.Amount)
			}
			e.now = time.Date(2026, 3, 25, 12, 0, 0, 0, time.UTC)
			if _, then := e.homeForecast(""); then.Today.Amount != home.In30.Amount || !slices.Equal(then.Today.Missing, c.missing) {
				t.Errorf("on its day there are %v without %v, and %v were expected", then.Today.Amount, then.Today.Missing, home.In30.Amount)
			}
		})
	}
}

// Without an exchange rate for any cash account nobody knows what is left after a bill, and every page says so.
func TestNoPageForecastsCashWithoutARate(t *testing.T) {
	for name, c := range map[string]struct {
		opening int64
		known   bool
	}{"money without a rate": {1000_00, false}, "an empty account": {0, true}} {
		t.Run(name, func(t *testing.T) {
			e := newC52Env(t, time.Date(2026, 3, 15, 12, 0, 0, 0, time.UTC))
			e.addAccount("a-chf", "Swiss", domain.TypeChecking, "CHF", c.opening, domain.GroupOwnerID, false)
			e.addCategory("c-rent", "Rent", categories.Spending)
			if _, err := e.host.Recurring.Add(e.ctx, recurring.Draft{ID: "r-rent", Name: "Rent", Amount: money.New(-500_00, "USD"),
				Cadence: domain.CadenceMonthly, NextDue: c52Day(2026, 3, 25), CategoryID: "c-rent"}); err != nil {
				t.Fatal(err)
			}
			page, home := e.homeForecast("")
			cash := e.cash30()
			buy, err := e.host.Planning.Purchase(e.ctx, planning.PurchaseTry{Price: "5"})
			if err != nil {
				t.Fatal(err)
			}
			bills, err := e.host.Recurring.Page(e.ctx, recurring.View{})
			if err != nil {
				t.Fatal(err)
			}
			said := map[string]bool{
				"Home":          home.Known,
				"You can spend": page.Spendable.State != dashboard.Unknown,
				"Planning":      cash.State != planning.CashNoAccount,
				"a purchase":    buy.State != planning.PurchaseNoAccount,
				"Bills":         bills.Opening.Case != recurring.CaseNoCash,
			}
			for where, known := range said {
				if known != c.known {
					t.Errorf("%s: known = %v, want %v", where, known, c.known)
				}
			}
			if home.In30.Amount != cash.End && c.known || home.In90.Amount != home.Today.Amount && !c.known {
				t.Errorf("Home says %v and Planning %v", home.In30, cash.End)
			}
			if !c.known {
				for where, missing := range map[string][]string{"Home": home.In30.Missing, "Planning": cash.Missing, "a purchase": buy.Missing, "Bills": bills.Opening.Missing} {
					if !slices.Equal(missing, []string{"CHF"}) {
						t.Errorf("%s misses %v", where, missing)
					}
				}
			}
		})
	}
}
