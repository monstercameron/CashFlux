// SPDX-License-Identifier: MIT

package setup_test

import (
	"encoding/json"
	"reflect"
	"testing"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/kernel/setup"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/notify"
	"github.com/monstercameron/CashFlux/internal/prefs"
	firststeps "github.com/monstercameron/CashFlux/internal/setup"
)

// What the household has decided comes before what people in the region use. Going on with it changes
// nothing, and no exchange rate is lost by choosing another currency here.
func TestAChoiceIsKept(t *testing.T) {
	const german, american = "de-DE", "en-US"
	marks := func(names ...string) map[string]string {
		out := map[string]string{}
		for _, name := range names {
			out[name] = firststeps.Chosen
		}
		return out
	}
	for name, tt := range map[string]struct {
		settings, prefs, limits string
		kept                    [3]string // another stored value: its table, its name and its text
		marks                   map[string]string
		language                string
		currency                string
		week                    setup.WeekStart
		done, fixed             bool
	}{
		"nothing chosen, Germany": {language: german, currency: "EUR", week: prefs.WeekMonday},
		"nothing chosen, America": {language: american, currency: "USD", week: prefs.WeekSunday},
		"nothing saved":           {settings: `{}`, language: german, currency: "EUR", week: prefs.WeekMonday},
		"the euro, from an older version": {settings: `{"baseCurrency":"EUR"}`,
			language: american, currency: "EUR", week: prefs.WeekSunday, done: true},
		"the euro with its week, from an older version": {settings: `{"baseCurrency":"EUR"}`, prefs: `{"weekStart":"monday"}`,
			language: american, currency: "EUR", week: prefs.WeekMonday, done: true},
		"the dollar, on record": {marks: marks(firststeps.CurrencyChosenKey), language: german, currency: "USD", week: prefs.WeekSunday, done: true},
		"weeks from Saturday":   {prefs: `{"weekStart":"saturday"}`, language: german, currency: "EUR", week: prefs.WeekSaturday},
		"weeks from Sunday, on record": {prefs: `{"weekStart":"sunday"}`, marks: marks(firststeps.WeekChosenKey),
			language: german, currency: "EUR", week: prefs.WeekSunday},
		"a typed rate": {settings: `{"baseCurrency":"USD","fxRates":{"EUR":1.08},"fxUpdatedAt":{"EUR":"2026-03-01T00:00:00Z"}}`,
			language: german, currency: "USD", week: prefs.WeekSunday, done: true, fixed: true},
		"a typed rate without a day": {settings: `{"baseCurrency":"EUR","fxRates":{"USD":0.93}}`,
			language: american, currency: "EUR", week: prefs.WeekSunday, done: true, fixed: true},
		"a limit for alerts": {limits: `{"enabled":{},"thresholds":{"` + notify.RuleLarge + `":50000}}`,
			language: german, currency: "USD", week: prefs.WeekSunday, done: true, fixed: true},
		"the least a paycheck brings": {prefs: `{"budgetPaycheckMinMinor":50000}`,
			language: german, currency: "USD", week: prefs.WeekSunday, done: true, fixed: true},
		"what is added for retirement": {kept: [3]string{"settingskv", "cashflux:retirement-plan", `{"contribution":1200000}`},
			language: german, currency: "USD", week: prefs.WeekSunday, done: true, fixed: true},
		"the cash to keep": {kept: [3]string{"appkv", "cashflux:keep", `{"Amount":50000,"Currency":"USD"}`},
			language: german, currency: "USD", week: prefs.WeekSunday, done: true, fixed: true},
		"a saved view without an amount": {kept: [3]string{"settingskv", "cashflux:saved-txn-views", `{"a":"{\"id\":\"a\",\"name\":\"Food\"}"}`},
			language: german, currency: "EUR", week: prefs.WeekMonday},
	} {
		t.Run(name, func(t *testing.T) {
			f, area := open(t)
			if tt.settings == "" {
				tt.settings = `{"baseCurrency":"USD"}`
			}
			f.Store.Write(t, "settings", "app", json.RawMessage(tt.settings))
			if tt.prefs != "" {
				f.Store.Write(t, "settingskv", prefs.StorageKey, tt.prefs)
			}
			if tt.limits != "" {
				f.Store.Write(t, "settingskv", notify.RuleConfigKey(), tt.limits)
			}
			if tt.kept[0] != "" {
				f.Store.Write(t, tt.kept[0], tt.kept[1], tt.kept[2])
			}
			for key, value := range tt.marks {
				f.Store.Write(t, "appkv", key, value)
			}
			page := read(t, area, tt.language)
			if page.Currency != tt.currency || page.WeekStart != tt.week || page.CurrencyFixed != tt.fixed || page.Steps[0].Done != tt.done {
				t.Errorf("%s, weeks from %s, fixed %v, done %v", page.Currency, page.WeekStart, page.CurrencyFixed, page.Steps[0].Done)
			}
			before := f.Store.Dump()
			if tt.fixed {
				for _, code := range currency.Codes() {
					if code != page.Currency {
						_, err := area.SetCurrency(t.Context(), code, page.WeekStart)
						problem(t, err, "currency", setup.ProblemCurrencyFixed)
					}
				}
			}
			if !tt.done {
				return // Going on answers the question.
			}
			receipt, err := area.SetCurrency(t.Context(), page.Currency, page.WeekStart)
			if err != nil || receipt.Changed() || !reflect.DeepEqual(f.Store.Dump(), before) {
				t.Errorf("going on with what is there: %+v, %v", receipt, err)
			}
		})
	}
}

// A person who goes on with the suggestion has chosen it, also when it is what the household has.
func TestGoingOnWithTheSuggestionIsAChoice(t *testing.T) {
	f, area := open(t)
	kerneltest.Seed(t, f, kernel.Members, domain.Member{ID: "m-you", Name: "You"})
	page := read(t, area, "en-US")
	if _, err := area.SetCurrency(t.Context(), page.Currency, page.WeekStart); err != nil {
		t.Fatal(err)
	}
	if page := read(t, area, "de-DE"); page.Currency != "USD" || page.WeekStart != prefs.WeekSunday || !page.Steps[0].Done {
		t.Errorf("%s, weeks from %s", page.Currency, page.WeekStart)
	}
}

// Another first day of the week cuts weekly budgets into other weeks. What somebody saved for one week
// goes with it, in the same commit, and comes back with an undo. The amount holds from the day on which it did.
func TestAnotherFirstDayMovesTheWeeksOfBudgets(t *testing.T) {
	f, area := open(t)
	kerneltest.Seed(t, f, kernel.Members, domain.Member{ID: "m-you", Name: "You"})
	sunday := map[string]int64{"2026-03-15": 500}
	kerneltest.Seed(t, f, kernel.Budgets, domain.Budget{ID: "food", Name: "Food", OwnerID: domain.GroupOwnerID,
		Period: domain.PeriodWeekly, Limit: money.New(30000, "USD"), PeriodBoosts: sunday, LimitHistory: map[string]int64{"2026-03-15": 30000}})
	receipt, err := area.SetCurrency(t.Context(), "USD", prefs.WeekMonday)
	if err != nil {
		t.Fatal(err)
	}
	food := kerneltest.All(t, f, kernel.Budgets)[0]
	if !reflect.DeepEqual(food.PeriodBoosts, map[string]int64{"2026-03-16": 500}) || !reflect.DeepEqual(food.LimitHistory, map[string]int64{"2026-03-15": 30000}) {
		t.Errorf("got %v and %v", food.PeriodBoosts, food.LimitHistory)
	}
	if _, err := f.Undo(t.Context(), receipt); err != nil {
		t.Fatal(err)
	}
	if food := kerneltest.All(t, f, kernel.Budgets)[0]; !reflect.DeepEqual(food.PeriodBoosts, sunday) {
		t.Errorf("after the undo: %v", food.PeriodBoosts)
	}
}
