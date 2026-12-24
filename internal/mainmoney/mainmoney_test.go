// SPDX-License-Identifier: MIT

package mainmoney_test

import (
	"encoding/json"
	"errors"
	"reflect"
	"strconv"
	"strings"
	"testing"

	"github.com/monstercameron/CashFlux/internal/bills"
	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/mainmoney"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/notify"
	"github.com/monstercameron/CashFlux/internal/prefs"
	"github.com/monstercameron/CashFlux/internal/retirement"
)

// example is a value with amounts in dollars, and the same one after the household went over to the
// euro, with a dollar at 0.90 euro, and to the yen, with a dollar at 150.
type example struct {
	key                string // that of a place, or the kind of a record
	dollars, euro, yen string
	amounts            []string // what is found in it
	fields             []string // where the code keeps them, for TestEveryAmountIsConvertedOrLeftOnPurpose
}

var examples = []example{
	{
		key:     retirement.PlanKey,
		dollars: `{"contribution":1200000,"endYear":2050,"later":{"a":[1,2.50]},"returnPct":6.25,"spend":4000000}`,
		euro:    `{"contribution":1080000,"endYear":2050,"later":{"a":[1,2.50]},"returnPct":6.25,"spend":3600000}`,
		yen:     `{"contribution":1800000,"endYear":2050,"later":{"a":[1,2.50]},"returnPct":6.25,"spend":6000000}`,
		amounts: []string{"retirementAdd 12000.00", "retirementSpend 40000.00"},
		fields:  []string{"retirement.Plan.contribution", "retirement.Plan.spend"},
	},
	{
		key:     bills.PlanKey,
		dollars: `{"leadDays":3,"minKeepMinor":50000}`, euro: `{"leadDays":3,"minKeepMinor":45000}`, yen: `{"leadDays":3,"minKeepMinor":75000}`,
		amounts: []string{"keep 500.00"},
		fields:  []string{"bills.Plan.minKeepMinor"},
	},
	{
		key:     bills.PlanningKey,
		dollars: `{"affordReserveMinor":20000,"months":6,"runwayBufferMinor":30000}`,
		euro:    `{"affordReserveMinor":18000,"months":6,"runwayBufferMinor":27000}`,
		yen:     `{"affordReserveMinor":30000,"months":6,"runwayBufferMinor":45000}`,
		amounts: []string{"keep 300.00", "keep 200.00"},
		fields:  []string{"bills.Keep.runwayBufferMinor", "bills.Keep.affordReserveMinor"},
	},
	{
		key:     "cashflux:standing-instructions",
		dollars: `{"instructions":[{"amountMinor":100000,"id":"a","kind":"keep_liquid"},{"amountMinor":7,"id":"b","kind":"never_draw_from","subject":"x"}]}`,
		euro:    `{"instructions":[{"amountMinor":90000,"id":"a","kind":"keep_liquid"},{"amountMinor":7,"id":"b","kind":"never_draw_from","subject":"x"}]}`,
		yen:     `{"instructions":[{"amountMinor":150000,"id":"a","kind":"keep_liquid"},{"amountMinor":7,"id":"b","kind":"never_draw_from","subject":"x"}]}`,
		amounts: []string{"keep 1000.00"},
		fields:  []string{"standing.Instruction.amountMinor"},
	},
	{
		key:     "cashflux:allocate:config",
		dollars: `{"amountMinor":100001,"maxPerMinor":0,"profile":"balanced","reserveMinor":1}`,
		euro:    `{"amountMinor":90001,"maxPerMinor":0,"profile":"balanced","reserveMinor":1}`,
		yen:     `{"amountMinor":150002,"maxPerMinor":0,"profile":"balanced","reserveMinor":2}`,
		amounts: []string{"divide 1000.01", "divideKeep 0.01"},
		fields:  []string{"uistate.AllocConfig.amountMinor", "uistate.AllocConfig.reserveMinor"},
	},
	{
		key:     "cashflux:allocate:config",
		dollars: `{"maxPerMinor":30000}`, euro: `{"maxPerMinor":27000}`, yen: `{"maxPerMinor":45000}`,
		amounts: []string{"divideMost 300.00"},
		fields:  []string{"uistate.AllocConfig.maxPerMinor"},
	},
	{
		key:     "cashflux:debt:config",
		dollars: `{"defaultExtraMinor":10000,"defaultStrategy":"avalanche"}`,
		euro:    `{"defaultExtraMinor":9000,"defaultStrategy":"avalanche","extraCurrency":"EUR"}`,
		yen:     `{"defaultExtraMinor":15000,"defaultStrategy":"avalanche","extraCurrency":"JPY"}`,
		amounts: []string{"debtExtra 100.00"},
		fields:  []string{"uistate.DebtConfig.defaultExtraMinor"},
	},
	{
		// It names its currency, and is read with the exchange rate.
		key:     "cashflux:debt:config",
		dollars: `{"defaultExtraMinor":10000,"extraCurrency":"USD"}`,
		euro:    `{"defaultExtraMinor":10000,"extraCurrency":"USD"}`,
		yen:     `{"defaultExtraMinor":10000,"extraCurrency":"USD"}`,
	},
	{
		key:     "cashflux:tax-plan",
		dollars: `{"filing":"single","paidToDateMinor":300000,"priorYearIncomeMinor":9000000,"priorYearTaxMinor":1200000}`,
		euro:    `{"filing":"single","paidToDateMinor":270000,"priorYearIncomeMinor":8100000,"priorYearTaxMinor":1080000}`,
		yen:     `{"filing":"single","paidToDateMinor":450000,"priorYearIncomeMinor":13500000,"priorYearTaxMinor":1800000}`,
		amounts: []string{"taxLast 12000.00", "taxIncome 90000.00", "taxPaid 3000.00"},
		fields:  []string{"uistate.TaxPlan.priorYearTaxMinor", "uistate.TaxPlan.priorYearIncomeMinor", "uistate.TaxPlan.paidToDateMinor"},
	},
	{
		// One of the former page, one of the new one, and one that nobody can read.
		key: "cashflux:saved-txn-views",
		dollars: views(`{"criteria":{"amountMax":" 100.50 ","amountMin":"20","text":"café"},"id":"a","name":"Food & drink","threshold":40000}`,
			`{"id":"b","name":"","view":{"max":{"Amount":20000,"Currency":"USD"},"min":{"Amount":1000,"Currency":"GBP"},"time":{"kind":"month"}}}`),
		euro: views(`{"criteria":{"amountMax":"90.45","amountMin":"18.00","text":"café"},"id":"a","name":"Food & drink","threshold":36000}`,
			`{"id":"b","name":"","view":{"max":{"Amount":18000,"Currency":"EUR"},"min":{"Amount":900,"Currency":"EUR"},"time":{"kind":"month"}}}`),
		yen: views(`{"criteria":{"amountMax":"15075","amountMin":"3000","text":"café"},"id":"a","name":"Food & drink","threshold":60000}`,
			`{"id":"b","name":"","view":{"max":{"Amount":30000,"Currency":"JPY"},"min":{"Amount":1500,"Currency":"JPY"},"time":{"kind":"month"}}}`),
		amounts: []string{"viewFrom/Food & drink 20.00", "viewTo/Food & drink 100.50", "viewLimit/Food & drink 400.00", "viewFrom/b 10.00", "viewTo/b 200.00"},
		fields:  []string{"savedtxnview.SavedTxnView.threshold", "txnfilter.Criteria.amountMin", "txnfilter.Criteria.amountMax"},
	},
	{
		key:     "plan",
		dollars: `{"startBalance":1900000,"items":[{"label":"Rent","kind":"monthly","amount":-150000},{"label":"Gift","kind":"one_time","amount":-1}]}`,
		euro:    `{"startBalance":1710000,"items":[{"label":"Rent","kind":"monthly","amount":-135000},{"label":"Gift","kind":"one_time","amount":-1}]}`,
		yen:     `{"startBalance":2850000,"items":[{"label":"Rent","kind":"monthly","amount":-225000},{"label":"Gift","kind":"one_time","amount":-2}]}`,
		amounts: []string{"planStart/plan 19000.00", "planItem/plan/Rent -1500.00", "planItem/plan/Gift -0.01"},
		fields:  []string{"domain.Plan.startBalance", "domain.PlanItem.amount"},
	},
	{
		// It begins with what the household has.
		key: "plan", dollars: `{"startBalance":5,"household":true}`, euro: `{"startBalance":5,"household":true}`, yen: `{"startBalance":5,"household":true}`,
	},
	{
		key: "goal", dollars: `{"essentialBasisMinor":300000}`, euro: `{"essentialBasisMinor":270000}`, yen: `{"essentialBasisMinor":450000}`,
		amounts: []string{"essential/goal 3000.00"},
		fields:  []string{"domain.Goal.essentialBasisMinor"},
	},
	{
		key:     "settings",
		amounts: []string{"income 0.01", "paycheck 0.02", "flexible 0.03", "large 0.04", "low 0.05", "pay 0.06", "unusual 0.07", "sweepKeep 0.08"},
		fields: []string{"prefs.Prefs.monthlyIncomeMinor", "prefs.Prefs.budgetPaycheckMinMinor", "prefs.Prefs.sweepBufferMinor",
			"settings.Settings.flexBudget", "notify.RuleConfig.thresholds"},
	},
}

// views are saved views as they are stored, with one that cannot be read.
func views(all ...string) string {
	kept := map[string]string{"z": "{"}
	for i, view := range all {
		kept[string(rune('a'+i))] = view
	}
	raw, err := json.Marshal(kept)
	if err != nil {
		panic(err)
	}
	return string(raw)
}

func text(all []mainmoney.Amount) []string {
	var out []string
	for _, a := range all {
		where := string(a.Kind)
		for _, name := range []string{a.Name, a.Part} {
			if name != "" {
				where += "/" + name
			}
		}
		out = append(out, where+" "+money.FormatMinor(a.Money.Amount, 2))
	}
	return out
}

// times multiplies cents and rounds half away from zero. What is not nothing stays so.
func times(up, down int64, to string) func(money.Money) (money.Money, error) {
	return func(before money.Money) (money.Money, error) {
		if before.Currency != "USD" || before.IsZero() {
			return money.Money{}, errors.New("not an amount in dollars")
		}
		size, sign := before.Amount, int64(1)
		if size < 0 {
			size, sign = -size, -1
		}
		return money.New(sign*max(1, (2*size*up+down)/(2*down)), to), nil
	}
}

func TestExamples(t *testing.T) {
	places := map[string]mainmoney.Place{}
	for _, place := range mainmoney.Places() {
		places[place.Key] = place
	}
	tried := map[string]bool{}
	for _, e := range examples {
		tried[e.key] = true
		if e.key == "settings" {
			p := prefs.Prefs{MonthlyIncomeMinor: 1, BudgetPaycheckMinMinor: 2, SweepBufferMinor: 8, RoundUpGranularityMinor: 9}
			limits := notify.RuleConfig{Thresholds: map[string]int64{notify.RuleLarge: 4, notify.RuleLowBalance: 5, notify.RulePaycheck: 6, notify.RuleUnusual: 7, "default-bill-due": 3}}
			if got := text(mainmoney.InSettings(3, p, limits, "USD")); !reflect.DeepEqual(got, e.amounts) {
				t.Errorf("settings: %q", got)
			}
			if got := mainmoney.InSettings(0, prefs.Prefs{}, notify.RuleConfig{}, "USD"); len(got) != 0 {
				t.Errorf("nothing is set: %v", got)
			}
			continue
		}
		read, convert := places[e.key].Read, places[e.key].Convert
		switch e.key {
		case "plan":
			read, convert = record(func(p domain.Plan, change func(money.Money) (money.Money, error)) (domain.Plan, []mainmoney.Amount, error) {
				p.Name = "plan"
				p, found, err := mainmoney.Plan(p, "USD", change)
				p.Name = ""
				return p, found, err
			})
		case "goal":
			read, convert = record(func(g domain.Goal, change func(money.Money) (money.Money, error)) (domain.Goal, []mainmoney.Amount, error) {
				g.Name = "goal"
				g, found, err := mainmoney.Goal(g, "USD", change)
				g.Name = ""
				return g, found, err
			})
		}
		if got := text(read(e.dollars, "USD", nil)); !reflect.DeepEqual(got, e.amounts) {
			t.Errorf("%s holds %q, want %q", e.key, got, e.amounts)
		}
		for to, want := range map[string]string{"EUR": e.euro, "JPY": e.yen} {
			change := times(9, 10, to)
			if to == "JPY" {
				change = times(150, 100, to)
			}
			got, err := convert(e.dollars, "USD", to, nil, change)
			if err != nil || !sameJSON(t, got, want) {
				t.Errorf("%s in %s:\n%s, %v, want\n%s", e.key, to, got, err, want)
			}
		}
	}
	for key := range places {
		if !tried[key] {
			t.Errorf("%s has no example", key)
		}
	}
}

// record makes the two functions of a place from the one of a record.
func record[T any](of func(T, func(money.Money) (money.Money, error)) (T, []mainmoney.Amount, error)) (
	func(string, string, currency.Units) []mainmoney.Amount, func(string, string, string, currency.Units, func(money.Money) (money.Money, error)) (string, error),
) {
	open := func(raw string) (value T) {
		if err := json.Unmarshal([]byte(raw), &value); err != nil {
			panic(err)
		}
		return value
	}
	return func(raw, _ string, _ currency.Units) []mainmoney.Amount {
			_, found, err := of(open(raw), nil)
			if err != nil {
				panic(err)
			}
			return found
		}, func(raw, _, _ string, _ currency.Units, change func(money.Money) (money.Money, error)) (string, error) {
			value, _, err := of(open(raw), change)
			if err != nil {
				return "", err
			}
			out, err := json.Marshal(value)
			// What a record writes although it is empty is no part of the example.
			after, before := map[string]any{}, map[string]any{}
			if err := errors.Join(err, json.Unmarshal(out, &after), json.Unmarshal([]byte(raw), &before)); err != nil {
				return "", err
			}
			for name := range after {
				if _, ok := before[name]; !ok {
					delete(after, name)
				}
			}
			for _, item := range list(after["items"]) {
				if item, ok := item.(map[string]any); ok && item["id"] == "" {
					delete(item, "id")
				}
			}
			out, err = json.Marshal(after)
			return string(out), err
		}
}

func list(value any) []any { all, _ := value.([]any); return all }

func sameJSON(t *testing.T, a, b string) bool {
	t.Helper()
	open := func(raw string) (value any) {
		d := json.NewDecoder(strings.NewReader(raw))
		d.UseNumber()
		if err := d.Decode(&value); err != nil {
			t.Fatalf("%s: %v", raw, err)
		}
		return value
	}
	return a == b || reflect.DeepEqual(open(a), open(b))
}

// A value without an amount, and one that nobody can read, stay as they are, to the letter.
func TestTheRestStaysToTheLetter(t *testing.T) {
	for _, place := range mainmoney.Places() {
		for _, raw := range []string{"", "{", "null", "[]", "3", ` { "contribution" : 0 , "x": 1e2 } `, `{"contribution":-5,"minKeepMinor":"9","amountMinor":1.5}`, `{} {}`} {
			got, err := place.Convert(raw, "USD", "EUR", nil, times(9, 10, "EUR"))
			if got != raw || err != nil || len(place.Read(raw, "USD", nil)) != 0 {
				t.Errorf("%s: %q became %q, %v", place.Key, raw, got, err)
			}
		}
	}
	// An amount that cannot be converted changes nothing at all.
	refuse := errors.New("too large")
	for _, e := range examples {
		for _, place := range mainmoney.Places() {
			if place.Key != e.key || e.amounts == nil {
				continue
			}
			got, err := place.Convert(e.dollars, "USD", "EUR", nil, func(money.Money) (money.Money, error) { return money.Money{}, refuse })
			if got != e.dollars || !errors.Is(err, refuse) {
				t.Errorf("%s: %q, %v", e.key, got, err)
			}
		}
	}
}

func TestEntered(t *testing.T) {
	broken := errors.New("broken")
	for i, tt := range []struct {
		keep, taxes string
		want        bool
	}{
		{}, {keep: `{"Amount":0,"Currency":"USD"}`}, {keep: "{"}, {keep: `{"Amount":5,"Currency":"USD"}`, want: true},
		{taxes: `{"years":{"2026":{"filing":"single","income":{"minor":0,"currency":"USD"}}}}`},
		{taxes: `{"years":{"2026":{"list":[{"income":{"minor":100,"currency":"USD"}}]}}}`, want: true},
	} {
		got, err := mainmoney.Entered(func(key string, preserved bool) (string, error) {
			if preserved != (key != bills.KeepKey) {
				t.Errorf("%s is in the other place", key)
			}
			if preserved {
				return tt.taxes, nil
			}
			return tt.keep, nil
		})
		if got != tt.want || err != nil {
			t.Errorf("%s: %v, %v", strconv.Itoa(i), got, err)
		}
	}
	if _, err := mainmoney.Entered(func(string, bool) (string, error) { return "", broken }); !errors.Is(err, broken) {
		t.Errorf("got %v", err)
	}
}
