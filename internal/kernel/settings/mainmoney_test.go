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

// Records of older versions do not name their currency and were read in dollars. They stay in dollars when the
// household begins to count in euros and then in yen, no amount of them changes, and each Undo is exact. A holding
// in an account in euros stays a question about euros and dollars.
func TestOldRecordsKeepTheirCurrency(t *testing.T) {
	f, api, _ := household(t)
	bare := money.Money{Amount: 1234}
	holding := func(id, account string) domain.Holding {
		return domain.Holding{ID: id, AccountID: account, Name: id, Shares: 2, CostBasisMinor: 5000, CurrentPriceMinorPerShare: 3000}
	}
	sale := func(id, account string) domain.RealizedSale {
		closed := holding(id+" closed", account)
		return domain.RealizedSale{ID: id, AccountID: account, Name: id, Shares: 1, ProceedsMinor: 900, BasisMinor: 400, GainMinor: 500, SaleDetails: domain.SaleDetails{Closed: &closed}}
	}
	for id, code := range map[string]string{"us": "USD", "eu": "EUR", "bare": ""} {
		kerneltest.Seed(t, f, kernel.Accounts, domain.Account{ID: id, Name: id, OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared, Class: domain.ClassAsset,
			Type: domain.TypeInvestment, Currency: code, OpeningBalance: money.New(100000, code)})
		kerneltest.Seed(t, f, kernel.Holdings, holding("h "+id, id))
		kerneltest.Seed(t, f, kernel.RealizedSales, sale("s "+id, id))
	}
	kerneltest.Seed(t, f, kernel.Transactions, domain.Transaction{ID: "paid", AccountID: "bare", Date: today, Desc: "Paid", Amount: bare})
	kerneltest.Seed(t, f, kernel.Budgets, domain.Budget{ID: "food", Name: "Food", CategoryID: "food", OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared, Period: domain.PeriodMonthly, Limit: bare})
	kerneltest.Seed(t, f, kernel.Recurring, domain.Recurring{ID: "gym", Label: "Gym", Amount: money.Money{Amount: -1234}, AccountID: "us", Cadence: domain.CadenceMonthly, NextDue: today.AddDate(0, 0, 9)})
	kerneltest.Seed(t, f, kernel.Earmarks, domain.Earmark{ID: "move", DestinationID: "us", DestinationKind: domain.EarmarkKindAccount, Amount: bare})
	f.Store.Write(t, "appkv", mainmoney.TemplatesKey, `{"items":[{"id":"a","accountId":"us","amountMinor":5},{"id":"b","amountMinor":6}]}`)

	change := func(code, worth string) {
		t.Helper()
		before := f.Store.Dump()
		draft := settings.BaseDraft{Code: code, Worth: worth}
		seen, err := api.PreviewBase(t.Context(), draft)
		if err != nil {
			t.Fatal(err)
		}
		receipt, err := api.SetBase(t.Context(), draft, seen.Stamp)
		if err != nil {
			t.Fatal(err)
		}
		after := f.Store.Dump()
		for _, want := range []map[string]map[string]string{before, after} {
			if receipt, err = f.Undo(t.Context(), receipt); err != nil {
				t.Fatal(err)
			}
			got := f.Store.Dump()
			delete(got, kernel.History.Table())
			delete(want, kernel.History.Table())
			if !reflect.DeepEqual(got, want) {
				t.Errorf("%s: an Undo or a Redo is not exact", code)
			}
		}
	}
	for _, code := range []string{"EUR", "JPY", "USD", "EUR"} {
		change(code, "0.5")
		for _, a := range kerneltest.All(t, f, kernel.Accounts) {
			if want := map[string]string{"us": "USD", "eu": "EUR", "bare": "USD"}[a.ID]; want != "" && a.Currency != want {
				t.Errorf("%s: account %s is in %q", code, a.ID, a.Currency)
			}
		}
		named := func(what, account, currency, entered string) {
			t.Helper()
			want := [2]string{"USD", ""}
			if account == "eu" {
				want = [2]string{"", "USD"}
			}
			if got := [2]string{currency, entered}; got != want {
				t.Errorf("%s: %s is %q, want %q", code, what, got, want)
			}
		}
		for _, h := range kerneltest.All(t, f, kernel.Holdings) {
			named(h.ID, h.AccountID, h.Currency, h.Entered)
			if h.CostBasisMinor != 5000 || h.CurrentPriceMinorPerShare != 3000 {
				t.Errorf("%s: amounts of %s changed", code, h.ID)
			}
		}
		for _, s := range kerneltest.All(t, f, kernel.RealizedSales) {
			named(s.ID, s.AccountID, s.Currency, s.Entered)
			named(s.Closed.ID, s.AccountID, s.Closed.Currency, s.Closed.Entered)
			if s.GainMinor != 500 {
				t.Errorf("%s: amounts of %s changed", code, s.ID)
			}
		}
		if b := kerneltest.All(t, f, kernel.Budgets)[0]; b.Limit != money.New(1234, "USD") {
			t.Errorf("%s: the budget is %v", code, b.Limit)
		}
		if r := kerneltest.All(t, f, kernel.Recurring)[0]; r.Amount != money.New(-1234, "USD") {
			t.Errorf("%s: the bill is %v", code, r.Amount)
		}
		if e := kerneltest.All(t, f, kernel.Earmarks)[0]; e.Amount != money.New(1234, "USD") {
			t.Errorf("%s: what is to be moved is %v", code, e.Amount)
		}
		if got := valueOf(t, f, "appkv", mainmoney.TemplatesKey); strings.Count(got, `"currency":"USD"`) != 2 {
			t.Errorf("%s: the templates are %s", code, got)
		}
	}
}
