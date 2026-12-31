// SPDX-License-Identifier: MIT

package mainmoney

import (
	"encoding/json"
	"fmt"
	"maps"
	"slices"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/txntemplate"
)

// Answer says what the amounts of an older record are that does not name their currency.
type Answer struct {
	// Currency is what they are in.
	Currency string
	// Then is the currency in whose smallest units the numbers were stored, which is what the household counted in
	// when they were entered: 100000 stored as dollars is 1,000.00 of any currency. Empty is enough when every
	// currency that it can have been has as many decimals.
	Then string
}

// Answers returns what the numbers can mean when they are in the currency code, each once. then are the currencies
// that the household can have counted in, the likeliest first.
func Answers(code string, then []string, units currency.Units) []Answer {
	var out []Answer
	seen := map[int]bool{}
	for _, was := range then {
		if decimals := units.Decimals(was); !seen[decimals] {
			seen[decimals] = true
			out = append(out, Answer{Currency: code, Then: was})
		}
	}
	return out
}

// Then returns the currencies that the household can have counted in when a record was entered that is said to be in
// the currency code. told means that entered is what the books say it was. Otherwise it is only what the household
// counts in by now, and code itself comes first: whoever says dollars has most likely entered them as such.
func Then(code, entered string, told bool, known []string) []string {
	if told {
		return []string{entered, code}
	}
	return slices.Concat([]string{code, entered}, known)
}

// Settled returns an answer that says in what the numbers were stored. ok is false when it does not, and that makes
// a difference.
func (a Answer) Settled(then []string, units currency.Units) (Answer, bool) {
	if a.Then != "" {
		return a, true
	}
	if all := Answers(a.Currency, then, units); len(all) == 1 {
		return all[0], true
	}
	return a, false
}

// Known returns every currency that the household has or ever had a rate for, or an account in, by code.
func Known(rates currency.Rates, unread []string, accounts []domain.Account) []string {
	all := map[string]bool{rates.Base: true}
	add := func(codes ...string) {
		for _, code := range codes {
			if currency.Valid(code) {
				all[code] = true
			}
		}
	}
	add(slices.Collect(maps.Keys(rates.Rates))...)
	add(unread...)
	for _, past := range rates.Past {
		add(past.Base)
		add(slices.Collect(maps.Keys(past.Rates))...)
	}
	for _, a := range accounts {
		add(a.Currency)
	}
	return slices.Sorted(maps.Keys(all))
}

func (a Answer) minor(units currency.Units, amounts ...*int64) error {
	for _, amount := range amounts {
		var err error
		if *amount, err = units.Reread(*amount, a.Then, a.Currency); err != nil {
			return fmt.Errorf("mainmoney: %w", err)
		}
	}
	return nil
}

func (a Answer) byKey(units currency.Units, amounts map[string]int64) (map[string]int64, error) {
	out := maps.Clone(amounts)
	for key, minor := range out {
		if err := a.minor(units, &minor); err != nil {
			return nil, err
		}
		out[key] = minor
	}
	return out, nil
}

// money changes an amount that is in the assumed currency and leaves any other.
func (a Answer) money(units currency.Units, assumed string, m *money.Money) error {
	if m.Currency != assumed && m.Currency != "" || m.Currency == "" && m.Amount == 0 {
		return nil
	}
	m.Currency = a.Currency
	return a.minor(units, &m.Amount)
}

// Budget returns a budget whose currency was only assumed, with everything in it as the answer says.
func (a Answer) Budget(b domain.Budget, units currency.Units) (domain.Budget, error) {
	assumed := b.Limit.Currency
	b.Assumed = nil
	if err := a.money(units, assumed, &b.Limit); err != nil {
		return b, err
	}
	if err := a.money(units, assumed, &b.TargetAmount); err != nil {
		return b, err
	}
	for _, amounts := range []*map[string]int64{&b.LimitHistory, &b.PeriodBoosts, &b.PeriodTopups, &b.PeriodPoolCovers, &b.ReleasedCarry} {
		var err error
		if *amounts, err = a.byKey(units, *amounts); err != nil {
			return b, err
		}
	}
	if len(b.PeriodCovers) > 0 {
		covers := make(map[string]map[string]int64, len(b.PeriodCovers))
		for k, inner := range b.PeriodCovers {
			var err error
			if covers[k], err = a.byKey(units, inner); err != nil {
				return b, err
			}
		}
		b.PeriodCovers = covers
	}
	if b.RecurringCover != nil {
		cover := *b.RecurringCover
		b.RecurringCover = &cover
		return b, a.minor(units, &cover.AmountMinor)
	}
	return b, nil
}

// Bill does the same for a bill, with the amounts that it had before.
func (a Answer) Bill(r domain.Recurring, units currency.Units) (domain.Recurring, error) {
	assumed := r.Amount.Currency
	r.Assumed = nil
	r.PastAmounts = slices.Clone(r.PastAmounts)
	for i := range r.PastAmounts {
		if err := a.money(units, assumed, &r.PastAmounts[i].Amount); err != nil {
			return r, err
		}
	}
	r.History = slices.Clone(r.History)
	for i := range r.History {
		if err := a.money(units, assumed, &r.History[i].Amount); err != nil {
			return r, err
		}
	}
	return r, a.money(units, assumed, &r.Amount)
}

// Earmark does the same for a transfer still to be made. What is to arrive was worked out from it.
func (a Answer) Earmark(e domain.Earmark, units currency.Units) (domain.Earmark, error) {
	e.Assumed, e.Currency = nil, a.Currency
	return e, a.money(units, e.Amount.Currency, &e.Amount)
}

// Template does the same for the template with an id among the stored ones.
func (a Answer) Template(raw, id string, units currency.Units) (string, error) {
	return eachTemplate(raw, func(item object) (bool, error) {
		if item["id"] != id {
			return false, nil
		}
		number, _ := item["amountMinor"].(json.Number)
		minor, err := number.Int64()
		if err != nil {
			return false, fmt.Errorf("mainmoney: the amount of a template: %w", err)
		}
		if err := a.minor(units, &minor); err != nil {
			return false, err
		}
		delete(item, "assumed")
		item["currency"], item["amountMinor"] = a.Currency, json.Number(fmt.Sprint(minor))
		return true, nil
	})
}

// TemplatesKey is where the templates of payments are stored.
const TemplatesKey = txntemplate.Key

// eachTemplate goes through the stored templates and returns them with what change changed. Whatever else is in them
// stays, also what this version does not know. A value that cannot be read comes back as it is, because the page
// cannot read it either.
func eachTemplate(raw string, change func(item object) (bool, error)) (string, error) {
	o, err := decode(raw)
	if err != nil {
		return raw, nil
	}
	items, _ := o["items"].([]any)
	changed := false
	for _, each := range items {
		if item, ok := each.(object); ok {
			did, err := change(item)
			if err != nil {
				return raw, err
			}
			changed = changed || did
		}
	}
	if !changed {
		return raw, nil
	}
	return encode(o)
}
