// SPDX-License-Identifier: MIT

package mainmoney

import (
	"bytes"
	"cmp"
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"slices"
	"strconv"
	"strings"

	"github.com/monstercameron/CashFlux/internal/bills"
	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/retirement"
)

// Place is a stored value with amounts in it.
type Place struct {
	// Key is the name of the value.
	Key string
	// Preserved is set for a value that stays when the household's records are deleted.
	Preserved bool
	walk      func(o object, v *visit)
}

// Places returns the values whose amounts are plain numbers in the main currency.
func Places() []Place {
	return []Place{
		{Key: retirement.PlanKey, Preserved: true, walk: func(o object, v *visit) {
			v.number(o, "contribution", RetirementAdd, "")
			v.number(o, "spend", RetirementSpend, "")
		}},
		{Key: bills.PlanKey, walk: func(o object, v *visit) { v.number(o, "minKeepMinor", Keep, "") }},
		{Key: bills.PlanningKey, walk: func(o object, v *visit) {
			v.number(o, "runwayBufferMinor", Keep, "")
			v.number(o, "affordReserveMinor", Keep, "")
		}},
		{Key: "cashflux:standing-instructions", Preserved: true, walk: func(o object, v *visit) {
			list, _ := o["instructions"].([]any)
			for _, each := range list {
				if one, ok := each.(object); ok && one["kind"] == "keep_liquid" {
					v.number(one, "amountMinor", Keep, "")
				}
			}
		}},
		{Key: "cashflux:allocate:config", walk: func(o object, v *visit) {
			v.number(o, "amountMinor", Divide, "")
			v.number(o, "reserveMinor", DivideKeep, "")
			v.number(o, "maxPerMinor", DivideMost, "")
		}},
		{Key: "cashflux:debt:config", walk: func(o object, v *visit) {
			// The new page saves the currency with it, and then it is converted when it is read.
			if code, _ := o["extraCurrency"].(string); code == "" && v.number(o, "defaultExtraMinor", DebtExtra, "") {
				o["extraCurrency"] = v.to
			}
		}},
		{Key: "cashflux:tax-plan", Preserved: true, walk: func(o object, v *visit) {
			v.number(o, "priorYearTaxMinor", TaxLast, "")
			v.number(o, "priorYearIncomeMinor", TaxIncome, "")
			v.number(o, "paidToDateMinor", TaxPaid, "")
		}},
		{Key: "cashflux:saved-txn-views", Preserved: true, walk: savedViews},
	}
}

// Read returns the amounts of a stored value that are set. A value that cannot be read has none: the
// page it belongs to cannot read it either.
func (p Place) Read(raw, base string, units currency.Units) []Amount {
	o, err := decode(raw)
	if err != nil {
		return nil
	}
	v := visit{from: base, units: units}
	p.walk(o, &v)
	return v.found
}

// Convert returns the stored value with every amount changed from the main currency base into the
// currency to. Whatever else is in it stays, also what this version does not know. A value without an
// amount, and one that cannot be read, comes back as it is.
func (p Place) Convert(raw, base, to string, units currency.Units, change func(money.Money) (money.Money, error)) (string, error) {
	o, err := decode(raw)
	if err != nil {
		return raw, nil
	}
	v := visit{from: base, to: to, units: units, change: change}
	p.walk(o, &v)
	if v.err != nil || len(v.found) == 0 {
		return raw, v.err
	}
	return encode(o)
}

// Entered reports whether a household has entered an amount that names its currency under key: the cash
// to keep, or something for its taxes. It keeps its value when the main currency changes, as long as
// there is an exchange rate.
func Entered(read func(key string, preserved bool) (string, error)) (bool, error) {
	for _, at := range []struct {
		key, minor string
		preserved  bool
	}{{bills.KeepKey, "Amount", false}, {"cashflux:taxes", "minor", true}} {
		raw, err := read(at.key, at.preserved)
		if err != nil {
			return false, err
		}
		if o, err := decode(raw); err == nil && holds(o, at.minor) {
			return true, nil
		}
	}
	return false, nil
}

// holds reports whether there is a number other than zero under a name, however deep.
func holds(value any, name string) bool {
	switch value := value.(type) {
	case object:
		for key, each := range value {
			if n, ok := each.(json.Number); ok && key == name && n != "0" || holds(each, name) {
				return true
			}
		}
	case []any:
		return slices.ContainsFunc(value, func(each any) bool { return holds(each, name) })
	}
	return false
}

// savedViews goes through the saved views, which are kept as text by id. The former page typed the
// smallest and the largest amount as text. The new one keeps them with a currency, but reads them as
// amounts in the main one.
func savedViews(all object, v *visit) {
	for _, id := range slices.Sorted(maps.Keys(all)) {
		text, _ := all[id].(string)
		view, err := decode(text)
		if err != nil {
			continue
		}
		name, _ := view["name"].(string)
		name = cmp.Or(strings.TrimSpace(name), id)
		before := len(v.found)
		v.number(view, "threshold", ViewLimit, name)
		if criteria, ok := view["criteria"].(object); ok {
			v.typed(criteria, "amountMin", ViewFrom, name)
			v.typed(criteria, "amountMax", ViewTo, name)
		}
		if kept, ok := view["view"].(object); ok {
			for field, kind := range map[string]Kind{"min": ViewFrom, "max": ViewTo} {
				if limit, ok := kept[field].(object); ok && v.number(limit, "Amount", kind, name) {
					limit["Currency"] = v.to
				}
			}
		}
		slices.SortStableFunc(v.found[before:], func(a, b Amount) int { return strings.Compare(order(a.Kind), order(b.Kind)) })
		if v.change == nil || len(v.found) == before {
			continue
		}
		if all[id], err = encode(view); err != nil {
			v.err = err
			return
		}
	}
}

// order puts the smallest amount before the largest and the limit last.
func order(k Kind) string {
	return map[Kind]string{ViewFrom: "1", ViewTo: "2", ViewLimit: "3"}[k]
}

type object = map[string]any

// visit goes through the amounts of a value and changes them, if there is a change to make.
type visit struct {
	from, to string
	units    currency.Units
	change   func(money.Money) (money.Money, error)
	found    []Amount
	err      error
}

// number deals with an amount in the smallest unit. It reports whether it wrote another one. Pages read
// an amount below zero as none.
func (v *visit) number(o object, field string, kind Kind, name string) bool {
	n, _ := o[field].(json.Number)
	minor, err := n.Int64()
	if err != nil {
		return false
	}
	after, changed := v.amount(minor, kind, name)
	if changed {
		o[field] = json.Number(strconv.FormatInt(after, 10))
	}
	return changed
}

// typed deals with an amount as somebody typed it.
func (v *visit) typed(o object, field string, kind Kind, name string) {
	text, _ := o[field].(string)
	if strings.TrimSpace(text) == "" {
		return
	}
	minor, err := money.ParseMinor(strings.TrimSpace(text), v.units.Decimals(v.from))
	if err != nil {
		return
	}
	if minor, err = money.Abs(minor); err != nil {
		return
	}
	if after, changed := v.amount(minor, kind, name); changed {
		o[field] = money.FormatMinor(after, v.units.Decimals(v.to))
	}
}

func (v *visit) amount(minor int64, kind Kind, name string) (int64, bool) {
	if minor <= 0 || v.err != nil {
		return 0, false
	}
	before := money.New(minor, v.from)
	v.found = append(v.found, Amount{Kind: kind, Name: name, Money: before})
	if v.change == nil {
		return 0, false
	}
	after, err := v.change(before)
	if v.err = err; err != nil {
		return 0, false
	}
	return after.Amount, true
}

// decode reads an object and keeps every number as it is written.
func decode(raw string) (object, error) {
	d := json.NewDecoder(strings.NewReader(raw))
	d.UseNumber()
	var o object
	if err := d.Decode(&o); err != nil {
		return nil, fmt.Errorf("read a stored value: %w", err)
	}
	if _, err := d.Token(); err != io.EOF || o == nil {
		return nil, fmt.Errorf("read a stored value: it is not one object")
	}
	return o, nil
}

func encode(o object) (string, error) {
	var out bytes.Buffer
	e := json.NewEncoder(&out)
	e.SetEscapeHTML(false)
	if err := e.Encode(o); err != nil {
		return "", fmt.Errorf("store a value: %w", err)
	}
	return strings.TrimSuffix(out.String(), "\n"), nil
}
