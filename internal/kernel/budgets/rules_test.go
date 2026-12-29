// SPDX-License-Identifier: MIT

package budgets_test

import (
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/budgets"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/prefs"
	"github.com/monstercameron/CashFlux/internal/settings"
)

func rules(t *testing.T, api budgets.API) budgets.Rules {
	t.Helper()
	got, err := api.Rules(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	return got
}

func TestRules(t *testing.T) {
	f, api := small(t, limit("food", 10000))
	savePrefs(t, f, `{"weekStart":"monday","somethingNew":{"a":1}}`)
	want := budgets.Rules{
		Method: budgets.Simple, Sources: []budgets.Choice{{ID: "salary", Name: "Salary"}},
		Income:       budgets.Income{Kind: budgets.AllIncome, Months: 1, AtLeast: usd(0), Fixed: usd(0)},
		SuggestedPay: kernel.Total{Amount: usd(0)},
	}
	if got := rules(t, api); !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v\nwant %+v", got, want)
	}
	for _, tt := range []struct {
		set     budgets.Income
		want    budgets.Income
		planned int64
	}{
		{budgets.Income{Kind: budgets.Paychecks, AtLeast: usd(300001), Months: 2}, budgets.Income{Kind: budgets.Paychecks, AtLeast: usd(300001), Fixed: usd(0), Months: 2}, 0},
		{budgets.Income{Kind: budgets.FixedIncome, Fixed: usd(123456)}, budgets.Income{Kind: budgets.FixedIncome, AtLeast: usd(300001), Fixed: usd(123456), Months: 1}, 123456},
		{budgets.Income{Kind: budgets.IncomeFrom, CategoryIDs: []string{"salary"}, Months: 3}, budgets.Income{Kind: budgets.IncomeFrom, AtLeast: usd(300001), Fixed: usd(123456), CategoryIDs: []string{"salary"}, Months: 3}, 300000}, // of the two months on record
		{budgets.Income{Kind: budgets.AllIncome, Months: 2}, budgets.Income{Kind: budgets.AllIncome, AtLeast: usd(300001), Fixed: usd(123456), CategoryIDs: []string{"salary"}, Months: 2}, 300000},
	} {
		receipt, err := api.SetIncome(t.Context(), tt.set)
		if err != nil {
			t.Fatal(err)
		}
		if got := rules(t, api).Income; !reflect.DeepEqual(got, tt.want) {
			t.Errorf("got %+v, want %+v", got, tt.want)
		}
		if got := page(t, api, budgets.View{}); got.Income.Amount != usd(tt.planned) {
			t.Errorf("%s: the plan counts on %v, want %d", tt.set.Kind, got.Income.Amount, tt.planned)
		}
		if again, err := api.SetIncome(t.Context(), tt.set); err != nil || again.Changed() {
			t.Errorf("the same again: %+v, %v", again, err)
		}
		if _, err := f.Undo(t.Context(), receipt); err != nil {
			t.Fatal(err)
		}
		if _, err := api.SetIncome(t.Context(), tt.set); err != nil {
			t.Fatal(err)
		}
	}
	for name, tt := range map[string]struct {
		set  budgets.Income
		want string
	}{
		"no kind":                 {budgets.Income{Months: 1}, budgets.ProblemIncome},
		"no months":               {budgets.Income{Kind: budgets.AllIncome}, budgets.ProblemMonths},
		"too many months":         {budgets.Income{Kind: budgets.AllIncome, Months: 13}, budgets.ProblemMonths},
		"no amount":               {budgets.Income{Kind: budgets.FixedIncome, Fixed: usd(0)}, budgets.ProblemAmount},
		"fixed less than nothing": {budgets.Income{Kind: budgets.FixedIncome, Fixed: usd(-5)}, budgets.ProblemAmount},
		"another currency":        {budgets.Income{Kind: budgets.FixedIncome, Fixed: money.New(5, "EUR")}, budgets.ProblemCurrency},
		"less than nothing":       {budgets.Income{Kind: budgets.Paychecks, Months: 1, AtLeast: usd(-1)}, budgets.ProblemAmountOrZero},
		"no categories":           {budgets.Income{Kind: budgets.IncomeFrom, Months: 1}, budgets.ProblemIncomeCategory},
		"a spending category":     {budgets.Income{Kind: budgets.IncomeFrom, Months: 1, CategoryIDs: []string{"food"}}, budgets.ProblemIncomeCategory},
		"a category that left":    {budgets.Income{Kind: budgets.IncomeFrom, Months: 1, CategoryIDs: []string{"gone"}}, ""},
	} {
		if _, err := api.SetIncome(t.Context(), tt.set); err == nil || tt.want != "" && !slices.Equal(codes(err), []string{tt.want}) {
			t.Errorf("%s: %v", name, err)
		}
	}
	for _, on := range []bool{true, false} {
		if _, err := api.SetPoolLeftover(t.Context(), on); err != nil {
			t.Fatal(err)
		}
		if got := rules(t, api); got.PoolLeftover != on {
			t.Errorf("leftover is added: %t", got.PoolLeftover)
		}
	}
	raw, err := kernel.Query(t.Context(), f.Kernel, func(r kernel.Reader) (string, error) {
		raw, _, err := kernel.Value(r, kernel.SettingValues, prefs.StorageKey)
		return raw, err
	})
	if err != nil || !strings.Contains(raw, `"somethingNew":{"a":1}`) || !strings.Contains(raw, `"weekStart":"monday"`) {
		t.Errorf("other preferences changed: %s, %v", raw, err)
	}
}

// TestRemoveIncome fails when a typed income cannot be taken out again, or leaves anything behind (#739).
func TestRemoveIncome(t *testing.T) {
	for name, tt := range map[string]struct {
		saved, left string
		kind        budgets.IncomeKind
		months      int
	}{
		"the plan counts on it":                    {`{"budgetIncomeMode":"fixed","monthlyIncomeMinor":123456,"later":[1]}`, `{"later":[1]}`, budgets.AllIncome, 1},
		"typed in the setup of an earlier version": {`{"monthlyIncomeMinor":123456}`, `{}`, budgets.AllIncome, 1},
		"only kept": {`{"budgetIncomeAvgMonths":3,"budgetIncomeMode":"paychecks","monthlyIncomeMinor":123456}`,
			`{"budgetIncomeAvgMonths":3,"budgetIncomeMode":"paychecks"}`, budgets.Paychecks, 3},
	} {
		t.Run(name, func(t *testing.T) {
			f, api := small(t)
			savePrefs(t, f, tt.saved)
			before := f.Store.Dump()
			receipt, err := api.RemoveIncome(t.Context())
			if err != nil {
				t.Fatal(err)
			}
			if got := rules(t, api).Income; got.Kind != tt.kind || got.Months != tt.months || !got.Fixed.IsZero() {
				t.Errorf("income is %+v", got)
			}
			raw, err := kernel.Query(t.Context(), f.Kernel, func(r kernel.Reader) (string, error) {
				raw, _, err := kernel.Value(r, kernel.SettingValues, prefs.StorageKey)
				return raw, err
			})
			if err != nil || raw != tt.left {
				t.Errorf("left %s, %v, want %s", raw, err, tt.left)
			}
			if again, err := api.RemoveIncome(t.Context()); err != nil || again.Changed() {
				t.Errorf("again: %+v, %v", again, err)
			}
			if _, err := f.Undo(t.Context(), receipt); err != nil || !reflect.DeepEqual(f.Store.Dump(), before) {
				t.Errorf("undo: %v, left %v", err, f.Store.Dump())
			}
		})
	}
}

func TestClasses(t *testing.T) {
	f, api := small(t, limit("rent", 10000), limit("food", 10000))
	kerneltest.Seed(t, f, kernel.Categories, domain.Category{ID: "bread", Name: "Bread", ParentID: "food", Kind: domain.KindExpense, CategoryClass: "strange"})
	if _, err := api.Classify(t.Context(), map[string]budgets.Class{"rent": budgets.Fixed}); err != nil {
		t.Fatal(err)
	}
	got, err := api.Classes(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	want := []budgets.CategoryClass{
		{ID: "food", Name: "food", Icon: got[0].Icon, Class: budgets.Flexible},
		{ID: "bread", Name: "Bread", ParentID: "food", Parent: "food", Icon: got[1].Icon, Class: budgets.Flexible},
		{ID: "rent", Name: "rent", Icon: got[2].Icon, Class: budgets.Fixed},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v, want %+v", got, want)
	}
	if got[0].Icon == "" || got[1].Icon != got[0].Icon {
		t.Errorf("expected child to inherit parent icon, got %+v", got)
	}
}

// Monthly income in a currency without cents (JPY) round-trips in whole yen and refuses zero (#649).
func TestFixedMonthlyIncomeInYen(t *testing.T) {
	f, api := small(t)
	f.Store.Write(t, "settings", "app", settings.Settings{BaseCurrency: "JPY"})
	yen := money.New(300000, "JPY")
	if _, err := api.SetIncome(t.Context(), budgets.Income{Kind: budgets.FixedIncome, Fixed: yen}); err != nil {
		t.Fatal(err)
	}
	if got := rules(t, api).Income; got.Kind != budgets.FixedIncome || got.Fixed != yen {
		t.Errorf("got %+v, want %v", got, yen)
	}
	if _, err := api.SetIncome(t.Context(), budgets.Income{Kind: budgets.FixedIncome, Fixed: money.New(0, "JPY")}); err == nil || !slices.Equal(codes(err), []string{budgets.ProblemAmount}) {
		t.Errorf("zero yen income: %v", err)
	}
}

// Report specialist-8 L-3: active recurring paychecks entered during setup are summed to a monthly
// SuggestedPay on Rules so Budgets can offer them as a starting income.
func TestRulesSuggestsMonthlyIncomeFromRecurringPaychecks(t *testing.T) {
	f, api := small(t)
	if got := rules(t, api).SuggestedPay; !got.Amount.IsZero() || !got.Complete() {
		t.Fatalf("empty household SuggestedPay = %v, want nothing", got)
	}
	kerneltest.Seed(t, f, kernel.Recurring,
		domain.Recurring{ID: "pay", Label: "Paycheck", Amount: usd(120000), Cadence: domain.CadenceBiweekly},
		domain.Recurring{ID: "paused", Label: "Old job", Amount: usd(50000), Cadence: domain.CadenceMonthly, Paused: true},
		domain.Recurring{ID: "rent", Label: "Rent", Amount: usd(-90000), Cadence: domain.CadenceMonthly},
		domain.Recurring{ID: "unrated", Label: "Zloty gig", Amount: money.New(10000, "PLN"), Cadence: domain.CadenceMonthly},
	)
	got := rules(t, api).SuggestedPay
	if got.Amount != usd(260000) || !slices.Equal(got.Missing, []string{"PLN"}) {
		t.Errorf("SuggestedPay = %v, want $2,600.00 (1200 * 26 / 12) without PLN", got)
	}

	// Cover every recurring paycheck cadence conversion to monthly.
	cadences := []struct {
		cadence domain.RecurringCadence
		amt     int64
		want    int64
	}{
		{domain.CadenceDaily, 1200, 36500},
		{domain.CadenceWeekly, 1200, 5200},
		{domain.CadenceFourWeeks, 1200, 1300},
		{domain.CadenceSemimonthly, 50000, 100000},
		{domain.CadenceMonthly, 50000, 50000},
		{domain.CadenceQuarterly, 30000, 10000},
		{domain.CadenceTwiceAYear, 60000, 10000},
		{domain.CadenceYearly, 120000, 10000},
	}
	for _, tc := range cadences {
		t.Run(string(tc.cadence), func(t *testing.T) {
			f2, api2 := small(t)
			kerneltest.Seed(t, f2, kernel.Recurring, domain.Recurring{
				ID: "p", Label: "Pay", Amount: usd(tc.amt), Cadence: tc.cadence,
			})
			got := rules(t, api2).SuggestedPay
			if got.Amount != usd(tc.want) {
				t.Errorf("%s: SuggestedPay = %v, want %v", tc.cadence, got, usd(tc.want))
			}
		})
	}
}
