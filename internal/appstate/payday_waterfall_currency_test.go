// SPDX-License-Identifier: MIT

package appstate

import (
	"encoding/json"
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/ledger"
	"github.com/monstercameron/CashFlux/internal/money"
)

var payday = time.Date(2026, time.March, 18, 0, 0, 0, 0, time.UTC)

// payHome is a household in dollars that was paid $1,000.00, with accounts in several currencies.
func payHome(t *testing.T, rates string, goals ...domain.Goal) *App {
	t.Helper()
	app := newApp(t, false)
	settings := app.Settings()
	settings.BaseCurrency = "USD"
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	must(json.Unmarshal([]byte(rates), &settings.FXRates))
	must(app.PutSettings(settings))
	for id, code := range map[string]string{"dollars": "USD", "euros": "EUR", "yen": "JPY"} {
		must(app.PutAccount(domain.Account{ID: id, Name: "The " + id, OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared, Class: domain.ClassAsset,
			Type: domain.TypeSavings, Currency: code, OpeningBalance: money.New(200_000, code)}))
	}
	must(app.PutTransaction(domain.Transaction{ID: "pay", AccountID: "dollars", Desc: "Pay", Date: payday.AddDate(0, 0, -2), Amount: money.New(100_000, "USD")}))
	for _, g := range goals {
		must(app.PutGoal(g))
	}
	return app
}

// wants is a goal for a lot of money that asks for an amount each month.
func wants(id, account string, monthly money.Money, aside ...money.Money) domain.Goal {
	g := domain.Goal{ID: id, Name: id, OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared, AccountID: account, CurrentAmount: money.Zero(monthly.Currency),
		TargetAmount: money.New(10_000_000, monthly.Currency), MonthlyContribution: monthly}
	for _, amount := range aside {
		g.Allocations = append(g.Allocations, domain.GoalAllocation{AccountID: account, Amount: amount})
	}
	return g
}

func asideFor(app *App, id string) map[string]money.Money {
	out := map[string]money.Money{}
	for _, g := range app.Goals() {
		if g.ID == id {
			for _, allocation := range g.Allocations {
				out[allocation.AccountID] = allocation.Amount
			}
		}
	}
	return out
}

// Sharing out a payday added the number of dollars to the number of euros: $100.00 became €100.00 (#754).
func TestAPaydayIsSetAsideInTheCurrencyOfTheAccount(t *testing.T) {
	usd, eur, yen := func(n int64) money.Money { return money.New(n, "USD") }, func(n int64) money.Money { return money.New(n, "EUR") }, func(n int64) money.Money { return money.New(n, "JPY") }
	for name, tc := range map[string]struct {
		goal domain.Goal
		gets int64 // cents of a dollar
		want money.Money
	}{
		"dollars into euros that are there":           {wants("g", "euros", usd(10_000), eur(5_000)), 10_000, eur(13_000)},
		"dollars into a euro account":                 {wants("g", "euros", usd(10_000)), 10_000, eur(8_000)},
		"euros into dollars that are there":           {wants("g", "dollars", eur(8_000), usd(5_000)), 10_000, usd(15_000)},
		"dollars that somebody left in a euro one":    {wants("g", "euros", usd(10_000), usd(5_000)), 10_000, usd(15_000)},
		"a currency without cents":                    {wants("g", "yen", usd(10_000), yen(500)), 10_000, yen(10_500)},
		"one currency":                                {wants("g", "dollars", usd(10_000), usd(5_000)), 10_000, usd(15_000)},
		"no more than the euros that are free are":    {wants("g", "euros", usd(90_000), eur(160_000)), 50_000, eur(200_000)},
		"dollars count as euros in what is set aside": {wants("g", "euros", usd(90_000), usd(200_000)), 50_000, usd(250_000)},
	} {
		t.Run(name, func(t *testing.T) {
			app := payHome(t, `{"EUR": 1.25, "JPY": 0.01}`, tc.goal)
			p := app.WaterfallPlan(payday)
			if len(p.Lines) != 1 || p.Lines[0].AmountMinor != tc.gets || p.RemainderMinor != 100_000-tc.gets {
				t.Fatalf("it proposes %+v, want %d", p, tc.gets)
			}
			if err := app.ApplyWaterfall(p, payday); err != nil {
				t.Fatal(err)
			}
			if got := asideFor(app, "g"); !reflect.DeepEqual(got, map[string]money.Money{tc.goal.AccountID: tc.want}) {
				t.Errorf("set aside are %v, want %v", got, tc.want)
			}
			if p := app.WaterfallPlan(payday); p.HasProposal() {
				t.Errorf("it proposes the same money again: %+v", p)
			}
		})
	}
}

// What the split gives this month is not asked for again when more money comes.
func TestASecondPaydayAsksForTheRestOfTheMonth(t *testing.T) {
	app := payHome(t, `{"EUR": 1.25}`, wants("g", "euros", money.New(150_000, "USD")))
	if err := app.ApplyWaterfall(app.WaterfallPlan(payday), payday); err != nil {
		t.Fatal(err)
	}
	if p := app.WaterfallPreview(payday, 100_000); len(p.Lines) != 1 || p.Lines[0].AmountMinor != 50_000 {
		t.Errorf("the second one proposes %+v, want the 50000 that are left", p)
	}
}

// Without a rate there is no figure, and the person hears which rate is missing.
func TestAPaydayWithoutARate(t *testing.T) {
	usd := func(n int64) money.Money { return money.New(n, "USD") }
	app := payHome(t, `{"EUR": 1.25}`, wants("fine", "dollars", usd(10_000)), wants("yen", "dollars", money.New(9_000, "JPY")), wants("account", "yen", usd(10_000)),
		wants("aside", "dollars", usd(10_000), money.New(9_000, "JPY")), wants("gone", "", usd(10_000)))
	if err := app.PutTransaction(domain.Transaction{ID: "bonus", AccountID: "yen", Desc: "Bonus", Date: payday, Amount: money.New(5_000_000, "JPY")}); err != nil {
		t.Fatal(err)
	}
	p := app.WaterfallPlan(payday)
	if p.IncomeMinor != 100_000 || p.IncomeCount != 1 || !reflect.DeepEqual(p.IncomeMissing, []string{"JPY"}) {
		t.Errorf("yen were counted: %+v", p)
	}
	if got := app.EstimatedNextPaycheckMinor(payday); got != 100_000 {
		t.Errorf("the next paycheck is guessed as %d", got)
	}
	got := map[string]string{}
	for _, s := range p.Skipped {
		got[s.GoalID] = strings.TrimSpace(string(s.Reason) + " " + s.Currency)
	}
	// Yen lie in the dollar account too, so nobody knows what is free there.
	if want := map[string]string{"fine": "no_rate JPY", "yen": "no_rate JPY", "account": "no_rate JPY", "aside": "no_rate JPY", "gone": "no_linked_account"}; !reflect.DeepEqual(got, want) || len(p.Lines) != 0 {
		t.Errorf("left out are %v, want %v; lines %+v", got, want, p.Lines)
	}
}

// Nothing is written when one of the amounts cannot be converted, not even the ones before it.
func TestAPaydayThatCannotBeConvertedChangesNothing(t *testing.T) {
	usd := func(n int64) money.Money { return money.New(n, "USD") }
	app := payHome(t, `{"EUR": 1.25}`, wants("a", "dollars", usd(10_000)), wants("b", "yen", usd(10_000)))
	before := app.Goals()
	err := app.ApplyWaterfall(WaterfallProposal{Currency: "USD", Lines: []WaterfallLine{{GoalID: "a", AccountID: "dollars", AmountMinor: 100}, {GoalID: "b", AccountID: "yen", AmountMinor: 100}}}, payday)
	if !errors.Is(err, currency.ErrUnknownRate) {
		t.Errorf("dollars went into yen without a rate: %v", err)
	}
	if !reflect.DeepEqual(app.Goals(), before) || !app.WaterfallPlan(payday).HasProposal() {
		t.Errorf("it changed %+v", app.Goals())
	}
}

// Together the amounts never come to more than the account holds, however they are rounded.
func TestAPaydayNeverSetsMoreAsideThanThereIs(t *testing.T) {
	for _, rate := range []string{"0.0067", "0.3", "1.0837", "3.333", "151.7"} {
		var all []domain.Goal
		for _, id := range []string{"a", "b", "c", "d", "e"} {
			all = append(all, wants(id, "euros", money.New(19_999, "USD")))
		}
		app := payHome(t, `{"EUR": `+rate+`}`, all...)
		p := app.WaterfallPreview(payday, 1<<40)
		if len(p.Lines) == 0 {
			t.Fatalf("at %s it proposes nothing", rate)
		}
		if err := app.ApplyWaterfall(p, payday); err != nil {
			t.Fatal(err)
		}
		var sum int64
		for _, g := range all {
			sum += asideFor(app, g.ID)["euros"].Amount
		}
		for _, account := range app.Accounts() {
			if account.ID != "euros" {
				continue
			}
			if balance, err := ledger.Balance(account, app.TransactionsByAccount("euros")); err != nil || sum > balance.Amount {
				t.Errorf("at %s, %d of %v is set aside (%v)", rate, sum, balance, err)
			}
		}
	}
}
