// SPDX-License-Identifier: MIT

package settings_test

import (
	"encoding/json"
	"errors"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/monstercameron/CashFlux/internal/bills"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/kernel/settings"
	"github.com/monstercameron/CashFlux/internal/mainmoney"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/retirement"
)

// The amounts that plans, pages and saved views keep without a currency follow the main one, are shown
// before anything is saved, and come back with one undo (#747).
func TestPlansAndViewsFollowTheMainCurrency(t *testing.T) {
	f, api, _ := household(t)
	written := map[string][2]string{
		retirement.PlanKey:               {"settingskv", `{"contribution":1200000,"spendsNothing":true,"later":[1]}`},
		bills.PlanKey:                    {"appkv", `{"minKeepMinor":50000}`},
		bills.PlanningKey:                {"appkv", `{"runwayBufferMinor":50000,"affordReserveMinor":20000}`},
		"cashflux:standing-instructions": {"settingskv", `{"instructions":[{"id":"a","kind":"keep_liquid","amountMinor":50000}]}`},
		"cashflux:allocate:config":       {"appkv", `{"amountMinor":100000}`},
		"cashflux:debt:config":           {"appkv", `{"defaultExtraMinor":10000}`},
		"cashflux:tax-plan":              {"settingskv", `{"priorYearTaxMinor":1200000}`},
		"cashflux:saved-txn-views":       {"settingskv", `{"a":"{\"id\":\"a\",\"name\":\"Food\",\"threshold\":40000}"}`},
	}
	for key, value := range written {
		f.Store.Write(t, value[0], key, value[1])
	}
	kerneltest.Seed(t, f, kernel.Plans, domain.Plan{ID: "flat", Name: "Flat", HorizonMonths: 12, StartBalance: 1000000,
		Items: []domain.PlanItem{{ID: "rent", Label: "Rent", Kind: domain.PlanItemRecurring, Amount: -150000}}})
	kerneltest.Seed(t, f, kernel.Goals, domain.Goal{ID: "safe", Name: "Safe", Scope: domain.ScopeShared, OwnerID: domain.GroupOwnerID,
		TargetAmount: money.New(900000, "USD"), CurrentAmount: money.Zero("USD"), EssentialBasisMinor: 300000})
	stored := f.Store.Dump()

	// Changing the rate first makes round numbers: a dollar is €0.80 then.
	if _, err := api.SetRate(t.Context(), settings.RateEdit{RateDraft: settings.RateDraft{Code: "EUR", Worth: "1.25", Day: today}, Stamp: rateOf(t, api, "EUR").Stamp}); err != nil {
		t.Fatal(err)
	}
	before := f.Store.Dump()
	draft := settings.BaseDraft{Code: "EUR"}
	change, err := api.PreviewBase(t.Context(), draft)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(before, f.Store.Dump()) || reflect.DeepEqual(before, stored) {
		t.Fatal("a preview saves nothing")
	}
	var got []string
	for _, a := range change.Amounts {
		if a.Before.Currency != "USD" || a.After.Currency != "EUR" {
			t.Errorf("currencies of %+v", a)
		}
		got = append(got, strings.Join([]string{string(a.Kind), a.Name, a.Part, money.FormatMinor(a.Before.Amount, 2), money.FormatMinor(a.After.Amount, 2)}, "|"))
	}
	want := []string{
		"income|||4000.00|3200.00", "flexible|||900.00|720.00", "retirementAdd|||12000.00|9600.00",
		"keep|||500.00|400.00", "keep|||200.00|160.00", // $500 is saved in three places
		"divide|||1000.00|800.00", "debtExtra|||100.00|80.00", "taxLast|||12000.00|9600.00", "viewLimit|Food||400.00|320.00",
		"planStart|Flat||10000.00|8000.00", "planItem|Flat|Rent|-1500.00|-1200.00", "essential|Safe||3000.00|2400.00",
	}
	if !sameLines(got, want) {
		t.Errorf("shown before saving:\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}

	receipt, err := api.SetBase(t.Context(), draft, change.Stamp)
	if err != nil {
		t.Fatal(err)
	}
	for key, want := range map[string]string{
		retirement.PlanKey:               `{"contribution":960000,"later":[1],"spendsNothing":true}`,
		bills.PlanKey:                    `{"minKeepMinor":40000}`,
		bills.PlanningKey:                `{"affordReserveMinor":16000,"runwayBufferMinor":40000}`,
		"cashflux:standing-instructions": `{"instructions":[{"amountMinor":40000,"id":"a","kind":"keep_liquid"}]}`,
		"cashflux:allocate:config":       `{"amountMinor":80000}`,
		"cashflux:debt:config":           `{"defaultExtraMinor":8000,"extraCurrency":"EUR"}`,
		"cashflux:tax-plan":              `{"priorYearTaxMinor":960000}`,
		"cashflux:saved-txn-views":       `{"a":"{\"id\":\"a\",\"name\":\"Food\",\"threshold\":32000}"}`,
	} {
		if got := valueOf(t, f, written[key][0], key); got != want {
			t.Errorf("%s is %s, want %s", key, got, want)
		}
	}
	plan, goal := kerneltest.All(t, f, kernel.Plans)[0], kerneltest.All(t, f, kernel.Goals)[0]
	if plan.StartBalance != 800000 || plan.Items[0].Amount != -120000 || goal.EssentialBasisMinor != 240000 || goal.TargetAmount != money.New(900000, "USD") {
		t.Errorf("plan %+v, goal %+v", plan, goal)
	}
	if _, err := f.Undo(t.Context(), receipt); err != nil {
		t.Fatal(err)
	}
	for _, table := range []string{"appkv", "settingskv", "settings", kernel.Plans.Table(), kernel.Goals.Table()} {
		if after := f.Store.Dump()[table]; !reflect.DeepEqual(after, before[table]) {
			t.Errorf("%s after undoing: %v, want %v", table, after, before[table])
		}
	}
}

// All saved views are one value. So a view that was saved after a change of the main currency goes with
// it when that is undone from the history, and the person is told so first: it is one of the entries.
func TestAViewSavedLaterGoesWithTheChangeAndIsNamed(t *testing.T) {
	f, api, _ := household(t)
	f.Store.Write(t, "settingskv", "cashflux:saved-txn-views", `{"a":"{\"id\":\"a\",\"name\":\"Food\",\"threshold\":40000}"}`)
	draft := settings.BaseDraft{Code: "EUR"}
	change, err := api.PreviewBase(t.Context(), draft)
	if err != nil {
		t.Fatal(err)
	}
	receipt, err := api.SetBase(t.Context(), draft, change.Stamp)
	if err != nil {
		t.Fatal(err)
	}
	later, err := f.Do(t.Context(), kernel.Command{Name: "test.saveView", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
		return kernel.SetValue(tx, kernel.SettingValues, "cashflux:saved-txn-views", `{"b":"{\"id\":\"b\",\"name\":\"Trips\"}"}`)
	}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.Undo(t.Context(), receipt); !errors.Is(err, kernel.ErrConflict) {
		t.Errorf("the message undoes only its own change: %v", err)
	}
	var named []string
	if _, err := f.Reverse(t.Context(), receipt.EntryID, func(_ *kernel.Tx, r kernel.Reversal) error {
		for _, entry := range r.Entries {
			named = append(named, entry.ID)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if want := []string{later.EntryID, receipt.EntryID}; !slices.Equal(named, want) {
		t.Errorf("named %v, want %v", named, want)
	}
	if views := valueOf(t, f, "settingskv", "cashflux:saved-txn-views"); !strings.Contains(views, "40000") || strings.Contains(views, "Trips") {
		t.Errorf("the views are %s", views)
	}
}

// A preview that somebody saw does not count any more once one of its amounts has changed.
func TestAnotherAmountNeedsAnotherLook(t *testing.T) {
	f, api, _ := household(t)
	f.Store.Write(t, "settingskv", retirement.PlanKey, `{"contribution":1200000}`)
	draft := settings.BaseDraft{Code: "EUR"}
	change, err := api.PreviewBase(t.Context(), draft)
	if err != nil {
		t.Fatal(err)
	}
	f.Store.Write(t, "settingskv", retirement.PlanKey, `{"contribution":1300000}`)
	if _, err := api.SetBase(t.Context(), draft, change.Stamp); err == nil || must(t, api.Currencies).Base != "USD" {
		t.Errorf("saved what nobody saw: %v", err)
	}
	if change, err = api.PreviewBase(t.Context(), draft); err != nil || change.Amounts[len(change.Amounts)-1].Kind != mainmoney.RetirementAdd {
		t.Errorf("%+v, %v", change, err)
	}
}

func sameLines(a, b []string) bool {
	count := map[string]int{}
	for _, line := range a {
		count[line]++
	}
	for _, line := range b {
		count[line]--
	}
	for _, n := range count {
		if n != 0 {
			return false
		}
	}
	return true
}

func valueOf(t *testing.T, f *kerneltest.Fixture, table, key string) (text string) {
	t.Helper()
	if err := json.Unmarshal([]byte(f.Store.Dump()[table][key]), &text); err != nil {
		t.Fatalf("%s: %v", key, err)
	}
	return text
}
