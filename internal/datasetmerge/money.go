// SPDX-License-Identifier: MIT

package datasetmerge

import (
	"cmp"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/mainmoney"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/store"
)

// ErrNoRate means that a plan or a goal of the source counts in its main currency, the target has another one, and neither
// household has an exchange rate between the two.
var ErrNoRate = errors.New("there is no exchange rate between the main currencies of the two households; add one in one of them first")

// settleMoney makes every amount of the source mean the same in the target. An amount without a currency beside it counts in the
// main currency of its household, so with another one it gets the currency that it was in. A plan and a goal have no place for
// that, so their amounts are converted, as they are when a household changes its main currency. It returns the main currency of
// the source when the target has another one.
func settleMoney(into, from *household) (string, error) {
	units, err := store.JoinUnits(into.ds, from.ds)
	if err != nil {
		return "", err
	}
	own, theirs := &into.ds.Settings, from.ds.Settings
	own.TwoDecimals = units
	if _, set := into.doc["settings"]; !set {
		// The target is empty and counts in nothing yet.
		own.BaseCurrency, own.FXRates, own.FXUpdatedAt, own.PastRates = theirs.BaseCurrency, theirs.FXRates, theirs.FXUpdatedAt, theirs.PastRates
	}
	to, base := mainOf(own.BaseCurrency), mainOf(theirs.BaseCurrency)
	// A household that names no main currency counts in dollars, and store.Import then names none either.
	spell(&into.ds, to)
	spell(&from.ds, base)
	if to == base {
		return "", nil
	}
	return base, convert(&from.ds, base, to, own.RatesIn(to), theirs.RatesIn(base))
}

// withoutRate returns the currencies of the source that the target cannot convert.
func (j *join) withoutRate() []string {
	own := j.into.ds.Settings
	rates := own.RatesIn(mainOf(own.BaseCurrency))
	var out []string
	var look func(value any)
	look = func(value any) {
		switch v := value.(type) {
		case []any:
			for _, each := range v {
				look(each)
			}
		case tree:
			for name, each := range v {
				code, ok := each.(string)
				if ok && strings.EqualFold(name, "currency") && code != "" && !rates.Has(code) && !slices.Contains(out, code) {
					out = append(out, code)
				}
				look(each)
			}
		}
	}
	for _, n := range j.order {
		if n.table != kernel.History.Table() {
			look(n.record)
		}
	}
	slices.Sort(out)
	return out
}

func mainOf(code string) string { return cmp.Or(code, "USD") }

// spell writes the currency into every record that names none. store.Import has done it for budgets, bills and money set aside.
func spell(ds *store.Dataset, base string) {
	in, bare := make(map[string]string), make(map[string]string)
	ds.Accounts = each(ds.Accounts, func(a domain.Account) domain.Account {
		a, changed := mainmoney.Account(a, base)
		if in[a.ID] = a.Currency; changed {
			bare[a.ID] = a.Currency
		}
		return a
	})
	ds.Transactions = each(ds.Transactions, func(t domain.Transaction) domain.Transaction {
		t, _ = mainmoney.Entry(t, bare[t.AccountID])
		return t
	})
	ds.Holdings = each(ds.Holdings, func(h domain.Holding) domain.Holding {
		h, _ = mainmoney.Holding(h, in[h.AccountID], base)
		return h
	})
	ds.RealizedSales = each(ds.RealizedSales, func(s domain.RealizedSale) domain.RealizedSale {
		s, _ = mainmoney.Sale(s, in[s.AccountID], base)
		return s
	})
}

func each[T any](records []T, change func(T) T) []T {
	records = slices.Clone(records)
	for i, record := range records {
		records[i] = change(record)
	}
	return records
}

// convert converts the amounts of plans and goals.
func convert(ds *store.Dataset, base, to string, tables ...currency.Rates) error {
	change := func(before money.Money) (money.Money, error) {
		for _, rates := range tables {
			if !rates.Has(base) || !rates.Has(to) {
				continue
			}
			after, err := rates.Convert(before, to)
			if err != nil {
				return after, err
			}
			if after.Amount == 0 { // zero would say that nobody set it
				after.Amount = int64(cmp.Compare(before.Amount, 0))
			}
			return after, nil
		}
		return money.Money{}, fmt.Errorf("%w: %s, %s", ErrNoRate, base, to)
	}
	var failed error
	ds.Plans = each(ds.Plans, func(p domain.Plan) domain.Plan {
		after, _, err := mainmoney.Plan(p, base, change)
		failed = cmp.Or(failed, err)
		return after
	})
	ds.Goals = each(ds.Goals, func(g domain.Goal) domain.Goal {
		after, _, err := mainmoney.Goal(g, base, change)
		failed = cmp.Or(failed, err)
		return after
	})
	return failed
}
