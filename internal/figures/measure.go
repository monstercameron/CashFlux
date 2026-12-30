// SPDX-License-Identifier: MIT

package figures

import (
	"maps"
	"reflect"
	"slices"

	"github.com/monstercameron/CashFlux/internal/currency"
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

func names(a, b map[string]float64) []string {
	return slices.Compact(slices.Sorted(slices.Values(slices.Concat(slices.Collect(maps.Keys(a)), slices.Collect(maps.Keys(b))))))
}

// healthNames are the figures that health returns.
var healthNames = func() map[string]bool {
	out := map[string]bool{healthScore: true}
	for _, name := range engineenv.HealthVarNames {
		out[name] = true
	}
	return out
}()

// health returns the figures behind the health score, and the score by the function its own page uses, from the
// same measures and with the same currencies left out. So it needs no other rates to try: a household whose
// only income has no exchange rate has no score, here as there.
func health(d engineenv.Data) reading {
	out, measured := engineenv.HealthAtoms(d)
	if !measured.Typical.Known() {
		// Without a finished month there is no average one. Nothing is not what it costs.
		for _, name := range []string{"typical_income", "typical_spending", "typical_cost"} {
			delete(out, name)
		}
	}
	if score := healthscore.Evaluate(measured.Inputs(true)); score.Band != healthscore.BandNoData {
		out[healthScore] = float64(score.Score)
	}
	missing, all := engineenv.HealthMissing(measured)
	missing[healthScore] = all
	return reading{values: out, missing: missing}
}

// cardsUsed adds how much of the limits of the cards is used. It is a figure of its own, not a formula over the
// two sums, for those are rounded. Without a card with a limit nothing is used, unless a rate is missing.
func (r *reading) cardsUsed(used engineenv.CardUse, err error) {
	if err != nil {
		return
	}
	if used.Limited || len(used.Missing) == 0 {
		r.values[creditUse] = float64(used.Percent)
	}
	if len(used.Missing) > 0 {
		r.missing[creditUse] = used.Missing // Without a rate there is a map.
	}
}

// typical returns the figures of an average month. Without a finished month there is none.
func typical(d engineenv.Data) map[string]float64 {
	out, month := engineenv.TypicalAtoms(d)
	if !month.Known() {
		return nil
	}
	return out
}

// counted returns the figures that need nothing but the records themselves, the totals among them.
func counted(d engineenv.Data) map[string]float64 {
	return engineenv.NewReading(d).Atoms(engineenv.Rest)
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
		for added := range maps.Values(b.PeriodBoosts) {
			use(money.New(added, b.Limit.Currency)) // to one period, also of a budget without a limit
		}
	}
	use(d.Everyday.In(d.Now))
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
	d.Rates = currency.Rates{Base: d.Rates.Base, Rates: rates, TwoDecimals: d.Rates.TwoDecimals}
	return d
}

// without returns the same records with every amount in one of the currencies set to zero. The
// records stay, so that they are still counted and keep their names.
func (r Records) without(codes []string) Records {
	d := r.Data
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
	return r
}

type eraser struct {
	codes []string
	base  string
}

func erase[T any](e eraser, records []T) []T {
	return e.copy(reflect.ValueOf(records), false).Interface().([]T)
}

var moneyType = reflect.TypeFor[money.Money]()

// copy returns a copy of v in which no amount is in one of the currencies. A record in one of them also has amounts that
// are only a number of minor units, such as the earlier limits of a budget. lost says that v is in such a record.
func (e eraser) copy(v reflect.Value, lost bool) reflect.Value {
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
		lost = lost || e.lost(v)
		for i := range v.NumField() {
			field := v.Type().Field(i)
			switch {
			case !field.IsExported():
			case field.Name == "Currency" && field.Type.Kind() == reflect.String && slices.Contains(e.codes, v.Field(i).String()):
				out.Field(i).SetString(e.base)
			default:
				out.Field(i).Set(e.copy(v.Field(i), lost))
			}
		}
	case reflect.Slice:
		if v.IsNil() {
			return v
		}
		out = reflect.MakeSlice(v.Type(), v.Len(), v.Len())
		for i := range v.Len() {
			out.Index(i).Set(e.copy(v.Index(i), lost))
		}
	case reflect.Map:
		if v.IsNil() {
			return v
		}
		out = reflect.MakeMapWithSize(v.Type(), v.Len())
		for _, key := range v.MapKeys() {
			out.SetMapIndex(key, e.copy(v.MapIndex(key), lost))
		}
	case reflect.Pointer:
		if v.IsNil() {
			return v
		}
		out = reflect.New(v.Type().Elem())
		out.Elem().Set(e.copy(v.Elem(), lost))
	case reflect.Int64:
		if lost {
			return out
		}
		return v
	default:
		return v
	}
	return out
}

// lost reports whether a record is in one of the currencies: it says so itself, or its own amount is.
func (e eraser) lost(record reflect.Value) bool {
	for i := range record.NumField() {
		field, value := record.Type().Field(i), record.Field(i)
		switch {
		case !field.IsExported():
		case field.Name == "Currency" && value.Kind() == reflect.String && slices.Contains(e.codes, value.String()):
			return true
		case value.Type() == moneyType && slices.Contains(e.codes, value.Interface().(money.Money).Currency):
			return true
		}
	}
	return false
}
