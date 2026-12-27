// SPDX-License-Identifier: MIT

package apphost_test

import (
	"maps"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/accountedit"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/accounts"
	"github.com/monstercameron/CashFlux/internal/kernel/categories"
	"github.com/monstercameron/CashFlux/internal/kernel/dashboard"
	"github.com/monstercameron/CashFlux/internal/kernel/notifications"
	"github.com/monstercameron/CashFlux/internal/kernel/recurring"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/notify"
)

// raised checks for alerts and returns what those of a kind are about.
func (e *c52Env) raised(ruleID string) []string {
	e.t.Helper()
	if _, err := e.host.Notifications.Check(e.ctx); err != nil {
		e.t.Fatal(err)
	}
	about := map[string]bool{}
	for _, tab := range []notifications.Tab{notifications.NeedsYou, notifications.Watching} {
		page, err := e.host.Notifications.Page(e.ctx, notifications.Lens{Tab: tab})
		if err != nil {
			e.t.Fatal(err)
		}
		for _, entry := range page.Entries {
			for _, alert := range entry.Alerts {
				if alert.RuleID == ruleID {
					about[alert.About.ID] = true
				}
			}
		}
	}
	return slices.Sorted(maps.Keys(about))
}

// Home, the alerts and the page of exchange rates ask for the same rates, whatever needs them.
func TestHomeAndAlertsAskForTheSameRates(t *testing.T) {
	put := func(plan func(*kernel.Tx) error) func(*c52Env) error {
		return func(e *c52Env) error {
			_, err := e.host.Kernel.Do(e.ctx, kernel.Command{Name: "test.put", Needs: kernel.EditRecords, Plan: plan})
			return err
		}
	}
	for _, tc := range []struct {
		name string
		add  func(*c52Env) error
		want []string
	}{
		{"nothing abroad", func(*c52Env) error { return nil }, nil},
		{"a bill", func(e *c52Env) error {
			_, err := e.host.Recurring.Add(e.ctx, recurring.Draft{ID: "r", Name: "Euro Sub", Amount: money.New(-50_00, "EUR"), Cadence: domain.CadenceMonthly, NextDue: c52Day(2026, 3, 25), CategoryID: "c-shop"})
			return err
		}, []string{"EUR"}},
		{"an empty account", func(e *c52Env) error {
			e.addAccount("a-chf", "Swiss", domain.TypeChecking, "CHF", 0, "", false)
			return nil
		}, nil},
		{"an account with money", func(e *c52Env) error {
			e.addAccount("a-chf", "Swiss", domain.TypeInvestment, "CHF", 100_00, "", false)
			return nil
		}, []string{"CHF"}},
		{"a goal", put(func(tx *kernel.Tx) error {
			return kernel.Put(tx, kernel.Goals, domain.Goal{ID: "g", Name: "Geneva", OwnerID: domain.GroupOwnerID, TargetAmount: money.New(1000_00, "CHF"), CurrentAmount: money.New(100_00, "CHF")})
		}), []string{"CHF"}},
		{"a finished goal", put(func(tx *kernel.Tx) error {
			return kernel.Put(tx, kernel.Goals, domain.Goal{ID: "g", Name: "Geneva", OwnerID: domain.GroupOwnerID, TargetAmount: money.New(100, "CHF"), CurrentAmount: money.New(100, "CHF"), Archived: true})
		}), nil},
		{"a budget", put(func(tx *kernel.Tx) error {
			return kernel.Put(tx, kernel.Budgets, domain.Budget{ID: "b", Name: "Oslo", OwnerID: domain.GroupOwnerID, CategoryID: "c-shop", Period: domain.PeriodMonthly, Limit: money.New(100_00, "NOK")})
		}), []string{"NOK"}},
		{"payments of an earlier month", put(func(tx *kernel.Tx) error {
			account := domain.Account{ID: "a-sek", Name: "Stockholm", OwnerID: domain.GroupOwnerID, Type: domain.TypeChecking, Class: domain.ClassAsset, Currency: "SEK", OpeningBalance: money.New(700_00, "SEK")}
			if err := kernel.Put(tx, kernel.Accounts, account); err != nil {
				return err
			}
			return kernel.Put(tx, kernel.Transactions, domain.Transaction{ID: "t", AccountID: "a-sek", CategoryID: "c-shop", Payee: "Hotel", Date: c52Day(2026, 1, 20), Amount: money.New(-700_00, "SEK")})
		}), []string{"SEK"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e := newC52Env(t, time.Date(2026, 3, 20, 12, 0, 0, 0, time.UTC))
			e.addAccount("a-usd", "Checking", domain.TypeChecking, "USD", 5000_00, "", false)
			e.addCategory("c-shop", "Shopping", categories.Spending)
			if err := tc.add(e); err != nil {
				t.Fatal(err)
			}
			asked := e.ratesAsked()
			if got := asked["Home, needs"]; !reflect.DeepEqual(got, tc.want) {
				t.Errorf("Home needs %v, want %v", got, tc.want)
			}
			if got := asked["Notifications"]; !reflect.DeepEqual(got, tc.want) {
				t.Errorf("the alerts name %v, want %v", got, tc.want)
			}
			if got := asked["Settings"]; !reflect.DeepEqual(got, tc.want) {
				t.Errorf("Settings asks for %v, want %v", got, tc.want)
			}
			if got := e.raised(notify.RuleMissingRate); !reflect.DeepEqual(got, tc.want) {
				t.Errorf("there are alerts about %v, want %v", got, tc.want)
			}
		})
	}
}

// Only cash that counts can run low. An account below zero is overdrawn whatever it is, as on Home.
func TestLowBalanceIsAboutCashThatCounts(t *testing.T) {
	e := newC52Env(t, time.Date(2026, 3, 20, 12, 0, 0, 0, time.UTC))
	add := func(id string, minor int64, details accountedit.Details) {
		t.Helper()
		details.Name, details.Currency, details.OwnerID = id, "USD", domain.GroupOwnerID
		if _, err := e.host.Accounts.Add(e.ctx, accounts.Draft{ID: id, Details: details, Start: &accounts.Start{Amount: money.New(minor, "USD")}}); err != nil {
			t.Fatal(err)
		}
	}
	add("a-low", 10_00, accountedit.Details{Type: domain.TypeChecking})
	add("b-enough", 900_00, accountedit.Details{Type: domain.TypeChecking})
	add("c-invested", 0, accountedit.Details{Type: domain.TypeInvestment})
	add("d-house", 10_00, accountedit.Details{Type: domain.TypeProperty})
	add("e-left-out", 10_00, accountedit.Details{Type: domain.TypeChecking, ExcludeNetWorth: true})
	add("f-locked", 10_00, accountedit.Details{Type: domain.TypeSavings, LockUntil: c52Day(2027, 1, 1)})
	add("g-overdrawn", -10_00, accountedit.Details{Type: domain.TypeInvestment})
	if got, want := e.raised(notify.RuleLowBalance), []string{"a-low", "g-overdrawn"}; !slices.Equal(got, want) {
		t.Errorf("alerts about %v, want %v", got, want)
	}
	home, err := e.host.Dashboard.Page(e.ctx, dashboard.View{})
	if err != nil {
		t.Fatal(err)
	}
	if !slices.ContainsFunc(home.Needs, func(n dashboard.Need) bool { return n.Kind == dashboard.NeedOverdrawn && n.RecordID == "g-overdrawn" }) {
		t.Errorf("Home does not name the overdrawn account: %+v", home.Needs)
	}
}
