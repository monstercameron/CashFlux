// SPDX-License-Identifier: MIT

package notifications_test

import (
	"slices"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/kernel/notifications"
	"github.com/monstercameron/CashFlux/internal/notify"
)

// lacking is the household with four accounts in trouble: Checking has $50 and pays gas of $80 on March 25, Small has $20
// and pays water of $30 tomorrow, Red is below zero and a card is over its limit.
func lacking(t *testing.T) (*kerneltest.Fixture, notifications.API) {
	t.Helper()
	f, n := household(t)
	asset := func(id, name string, minor int64) domain.Account {
		return domain.Account{ID: id, Name: name, Type: domain.TypeChecking, Class: domain.ClassAsset, Currency: "USD", OpeningBalance: usd(minor), BalanceAsOf: day(time.March, 18)}
	}
	kerneltest.Seed(t, f, kernel.Accounts, asset("small", "Small", 2000), asset("red", "Red", -700),
		domain.Account{ID: "visa", Name: "Visa", Type: domain.TypeCreditCard, Class: domain.ClassLiability, LiabilitySign: domain.LiabilityNegativeOwed,
			Currency: "USD", OpeningBalance: usd(-52500), CreditLimit: usd(50000), BalanceAsOf: day(time.March, 18)})
	bill := func(id, account string, minor int64, on int) domain.Recurring {
		return domain.Recurring{ID: id, Label: id, AccountID: account, Amount: usd(-minor), Cadence: domain.CadenceMonthly, NextDue: day(time.March, on)}
	}
	kerneltest.Seed(t, f, kernel.Recurring, bill("gas", "checking", 8000, 25), bill("water", "small", 3000, 19))
	check(t, n)
	return f, n
}

// told is what the alerts about accounts say, in the order of the page.
func told(t *testing.T, n notifications.API) (out []string) {
	t.Helper()
	for _, group := range board(t, n, notifications.View{}).Groups {
		for _, entry := range group.Entries {
			for _, a := range entry.Alerts {
				switch a.Kind {
				case notifications.Overdrawn, notifications.RunsShort, notifications.OverLimit, notifications.BalanceLow:
					out = append(out, string(a.Kind)+": "+a.Title.String()+" / "+a.Body.String())
				}
			}
		}
	}
	return out
}

func says(t *testing.T, when string, got []string, want ...string) {
	t.Helper()
	if !slices.Equal(got, want) {
		t.Errorf("%s:\n  got  %q\n  want %q", when, got, want)
	}
}

const (
	redIs      = "overdrawn: Red is overdrawn by $7.00 / Its balance is below zero"
	smallIs    = "runsShort: Small may be short by $10.00 / Not enough for what has to be paid tomorrow"
	checkingIs = "runsShort: Checking may be short by $30.00 / Not enough for what has to be paid in 7 days"
	visaIs     = "overLimit: Visa is $25.00 over its limit / The limit is $500.00"
)

// Each account is named once: Checking and Small are below the floor of $100 too, and nothing says that they run low.
func TestAccountsThatLackMoneyAreNamedOnce(t *testing.T) {
	_, n := lacking(t)
	says(t, "at first", told(t, n), redIs, smallIs, checkingIs, visaIs)
	var kinds []notifications.Kind
	for _, group := range board(t, n, notifications.View{}).Groups {
		for _, entry := range group.Entries {
			if kinds = append(kinds, entry.Kind); entry.Kind == notifications.RunsShort && entry.Alerts[0].About.ID != "small" && entry.Alerts[0].About.ID != "checking" {
				t.Errorf("about %+v", entry.Alerts[0].About)
			}
		}
	}
	// A bill due tomorrow stands after the accounts that cannot pay, and before the card.
	at := func(kind notifications.Kind) int { return slices.Index(kinds, kind) }
	if !(at(notifications.RunsShort) < at(notifications.BillDue) && at(notifications.BillDue) < at(notifications.OverLimit)) {
		t.Errorf("the order is %v", kinds)
	}
}

// An alert goes when money is there, and a dismissed one stays away while nothing changes, until the next week.
func TestAnAlertAboutAnAccountGoesWhenItIsSettled(t *testing.T) {
	f, n := lacking(t)
	week := notify.WeekKey(f.Clock.Now())
	if _, err := n.Dismiss(t.Context(), notify.RuleOverLimit+"@visa@"+week, notify.RuleRunsShort+"@checking@"+week); err != nil {
		t.Fatal(err)
	}
	check(t, n)
	says(t, "two were dismissed", told(t, n), redIs, smallIs)
	kerneltest.Seed(t, f, kernel.Transactions, domain.Transaction{ID: "more", AccountID: "small", Desc: "Cash", Date: day(time.March, 18), Amount: usd(1000)})
	check(t, n)
	says(t, "Small has just enough", told(t, n), redIs, "balanceLow: Small is running low / Below the $100.00 you set")
}

// The switches in Settings turn them off, and an account that nobody is told is short of is low again.
func TestAlertsAboutAccountsCanBeSwitchedOff(t *testing.T) {
	f, n := household(t)
	kerneltest.Seed(t, f, kernel.Recurring, domain.Recurring{ID: "gas", Label: "Gas", AccountID: "checking", Amount: usd(-8000), Cadence: domain.CadenceMonthly, NextDue: day(time.March, 25)})
	rules := notify.DefaultRuleConfig()
	rules.Enabled = map[string]bool{notify.RuleRunsShort: false}
	f.Store.Write(t, "settingskv", notify.RuleConfigKey(), notify.MarshalRuleConfig(rules))
	check(t, n)
	says(t, "switched off", told(t, n), "balanceLow: Checking is running low / Below the $100.00 you set")
}
