// SPDX-License-Identifier: MIT

package figures

import (
	"maps"
	"reflect"
	"slices"

	"github.com/monstercameron/CashFlux/internal/budgeting"
	"github.com/monstercameron/CashFlux/internal/credithealth"
	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/engineenv"
	"github.com/monstercameron/CashFlux/internal/healthscore"
	"github.com/monstercameron/CashFlux/internal/money"
)

// reading is what the engine made of the records.
type reading struct {
	values  map[string]float64
	missing map[string][]string
}

// The rates that stand in for a missing one to find out which figures depend on it.
func lowRate() money.Rate  { return worth(1, 1000) }
func highRate() money.Rate { return worth(1000, 1) }

func worth(num, den int64) money.Rate {
	rate, _ := money.NewRate(num, den) // it fails for a denominator of zero only
	return rate
}

// measure reads the figures. When a currency has no exchange rate, a figure that comes out the same
// whatever the rate is does not depend on it. Every other one is worked out without the amounts in
// that currency, and names it.
func measure(r Records, d engineenv.Data) reading {
	codes := unrated(d)
	if len(codes) == 0 {
		return reading{values: atoms(r, d)}
	}
	low := atoms(r, withRates(d, codes, ""))
	out := reading{values: map[string]float64{}, missing: map[string][]string{}}
	for _, code := range codes {
		high := atoms(r, withRates(d, codes, code))
		for _, name := range names(low, high) {
			a, inLow := low[name]
			b, inHigh := high[name]
			if a != b || inLow != inHigh {
				out.missing[name] = append(out.missing[name], code)
			}
		}
	}
	rest := atoms(without(r, d, codes))
	for _, name := range names(low, rest) {
		from := low
		if len(out.missing[name]) > 0 {
			from = rest
		}
		if v, ok := from[name]; ok {
			out.values[name] = v
		}
	}
	return out
}

func names(a, b map[string]float64) []string {
	return slices.Compact(slices.Sorted(slices.Values(slices.Concat(slices.Collect(maps.Keys(a)), slices.Collect(maps.Keys(b))))))
}

// atoms returns the figures that are read from the records. The two scores come from the functions
// their own pages use.
func atoms(r Records, d engineenv.Data) map[string]float64 {
	ledger := budgeting.NewNettedLedger(r.everything(), r.Links)
	if r.All != nil {
		mine := r.inView()
		ledger = slices.DeleteFunc(slices.Clone(ledger), func(t domain.Transaction) bool { return !mine[t.AccountID] })
	}
	d.Ledger = ledger
	out := engineenv.Atoms(d)
	budgets(out, d)
	measured := engineenv.HealthMeasures(d)
	if !measured.Typical.Known() {
		// Without a finished month there is no average one. Nothing is not what it costs.
		for _, name := range []string{"typical_income", "typical_spending", "typical_cost"} {
			delete(out, name)
		}
	}
	if in := measured.Inputs(false); len(in.Unavailable) == 0 {
		if score := healthscore.Evaluate(in); score.Band != healthscore.BandNoData {
			out[healthScore] = float64(score.Score)
		}
	}
	if credit := credithealth.EvaluateWithRates(engineenv.CreditInputs(d), d.Rates); credit.ProxyKnown {
		out[creditProxy] = float64(credit.ProxyScore)
	}
	return out
}

// unrated lists the currencies in the records, sorted, that have no exchange rate.
func unrated(d engineenv.Data) []string {
	used := map[string]bool{}
	use := func(amounts ...money.Money) {
		for _, m := range amounts {
			if m.Currency != "" && !m.IsZero() {
				used[m.Currency] = true
			}
		}
	}
	for _, a := range d.Accounts {
		use(a.OpeningBalance, a.CreditLimit, a.MinPayment)
	}
	for _, t := range d.Transactions {
		use(t.Amount)
	}
	for _, b := range d.Budgets {
		use(b.Limit)
	}
	for _, g := range d.Goals {
		use(g.TargetAmount, g.CurrentAmount)
		for _, part := range g.Allocations {
			use(part.Amount)
		}
	}
	for _, repeating := range d.Recurring {
		use(repeating.Amount)
	}
	maps.DeleteFunc(used, func(code string, _ bool) bool { return d.Rates.Has(code) })
	return slices.Sorted(maps.Keys(used))
}

// withRates gives every one of the currencies a low rate, and one of them a high one.
func withRates(d engineenv.Data, codes []string, high string) engineenv.Data {
	rates := maps.Clone(d.Rates.Rates)
	if rates == nil {
		rates = map[string]money.Rate{}
	}
	for _, code := range codes {
		rates[code] = lowRate()
		if code == high {
			rates[code] = highRate()
		}
	}
	d.Rates = currency.Rates{Base: d.Rates.Base, Rates: rates}
	return d
}

// without returns the same records with every amount in one of the currencies set to zero. The
// records stay, so that they are still counted and keep their names.
func without(r Records, d engineenv.Data, codes []string) (Records, engineenv.Data) {
	e := eraser{codes: codes, base: d.Rates.Base}
	d.Accounts = erase(e, d.Accounts)
	d.Transactions = erase(e, d.Transactions)
	d.Budgets = erase(e, d.Budgets)
	d.Goals = erase(e, d.Goals)
	d.Recurring = erase(e, d.Recurring)
	r.Links = erase(e, r.Links)
	if r.All != nil {
		r.All = erase(e, r.All)
	}
	r.Data = d
	return r, d
}

type eraser struct {
	codes []string
	base  string
}

func erase[T any](e eraser, records []T) []T {
	return e.copy(reflect.ValueOf(records)).Interface().([]T)
}

var moneyType = reflect.TypeFor[money.Money]()

// copy returns a copy of v in which no amount is in one of the currencies.
func (e eraser) copy(v reflect.Value) reflect.Value {
	if v.Type() == moneyType {
		if m := v.Interface().(money.Money); slices.Contains(e.codes, m.Currency) {
			return reflect.ValueOf(money.Zero(e.base))
		}
		return v
	}
	out := reflect.New(v.Type()).Elem()
	switch v.Kind() {
	case reflect.Struct:
		out.Set(v)
		for i := range v.NumField() {
			field := v.Type().Field(i)
			switch {
			case !field.IsExported():
			case field.Name == "Currency" && field.Type.Kind() == reflect.String && slices.Contains(e.codes, v.Field(i).String()):
				out.Field(i).SetString(e.base)
			default:
				out.Field(i).Set(e.copy(v.Field(i)))
			}
		}
	case reflect.Slice:
		if v.IsNil() {
			return v
		}
		out = reflect.MakeSlice(v.Type(), v.Len(), v.Len())
		for i := range v.Len() {
			out.Index(i).Set(e.copy(v.Index(i)))
		}
	case reflect.Map:
		if v.IsNil() {
			return v
		}
		out = reflect.MakeMapWithSize(v.Type(), v.Len())
		for _, key := range v.MapKeys() {
			out.SetMapIndex(key, e.copy(v.MapIndex(key)))
		}
	case reflect.Pointer:
		if v.IsNil() {
			return v
		}
		out = reflect.New(v.Type().Elem())
		out.Elem().Set(e.copy(v.Elem()))
	default:
		return v
	}
	return out
}
