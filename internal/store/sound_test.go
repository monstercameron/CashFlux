// SPDX-License-Identifier: MIT

package store

import (
	"errors"
	"math"
	"strings"
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
)

func TestADatasetThatContradictsItself(t *testing.T) {
	usd := func(minor int64) money.Money { return money.New(minor, "USD") }
	if err := SampleDataset().Sound(); err != nil {
		t.Errorf("the sample household: %v", err)
	}
	if err := (Dataset{}).Sound(); err != nil {
		t.Errorf("nothing: %v", err)
	}
	for name, change := range map[string]func(*Dataset){
		"an account without a currency":             func(ds *Dataset) { ds.Accounts[0].Currency, ds.Accounts[0].OpeningBalance.Currency = "", "" },
		"an account that opens in another currency": func(ds *Dataset) { ds.Accounts[0].OpeningBalance.Currency = "EUR" },
		"an opening balance beyond every sum":       func(ds *Dataset) { ds.Accounts[0].OpeningBalance.Amount = math.MinInt64 },
		"a rate beyond every sum":                   func(ds *Dataset) { ds.Accounts[0] = ds.Accounts[0].WithRateAPR(1e300) },
		"an earlier rate beyond every sum":          func(ds *Dataset) { ds.Accounts[0].RateHistory = []domain.RateChange{{APR: -1e300}} },
		"entries of a day beyond every sum": func(ds *Dataset) {
			ds.Accounts[0].SaidBalances = []domain.SaidBalance{{Entered: new(int64(math.MaxInt64))}}
		},
		"a text for a balance that no entry can have": func(ds *Dataset) {
			ds.Accounts[0].SaidBalances = []domain.SaidBalance{{Text: strings.Repeat("ñ", domain.LongestText+1)}}
		},
		"a share beyond every sum":   func(ds *Dataset) { ds.Accounts[0].OwnershipShares = map[string]int{"m1": math.MaxInt64} },
		"an amount beyond every sum": func(ds *Dataset) { ds.Transactions[0].Amount = usd(math.MaxInt64) },
		"a part of a payment beyond every sum": func(ds *Dataset) {
			ds.Transactions[0].Splits = []domain.CategorySplit{{Amount: usd(1)}, {Amount: usd(math.MaxInt64)}}
		},
		"an earlier amount beyond every sum": func(ds *Dataset) { ds.Budgets[0].LimitHistory = map[string]int64{"2026-01-01": math.MaxInt64} },
		"an earlier amount from no day on":   func(ds *Dataset) { ds.Budgets[0].LimitHistory = map[string]int64{"12026-01-01": 1} },
		"released carry beyond every sum":    func(ds *Dataset) { ds.Budgets[0].ReleasedCarry = map[string]int64{"2026-12-01": math.MaxInt64} },
		"released carry from no day on":      func(ds *Dataset) { ds.Budgets[0].ReleasedCarry = map[string]int64{"bad-date": 1} },
		"a budget for no time there is":      func(ds *Dataset) { ds.Budgets[0].Period = "blue moon" },
		"a balance beyond every sum":         func(ds *Dataset) { ds.BalanceSnapshots[0].BalanceMinor = math.MinInt64 },
		"a saved value of brackets":          func(ds *Dataset) { ds.KV = map[string]string{"cashflux:reports": strings.Repeat("[", 9000)} },
		"a debt plan extra beyond range": func(ds *Dataset) {
			ds.KV = map[string]string{"cashflux:debt:config": `{"defaultExtraMinor":9223372036854775807}`}
		},
		"a debt plan extra above int64": func(ds *Dataset) {
			ds.KV = map[string]string{"cashflux:debt:config": `{"defaultExtraMinor":99999999999999999999}`}
		},
		"a debt plan extra in scientific notation": func(ds *Dataset) {
			ds.KV = map[string]string{"cashflux:debt:config": `{"defaultExtraMinor":1e20}`}
		},
		"a fractional debt plan extra": func(ds *Dataset) {
			ds.KV = map[string]string{"cashflux:debt:config": `{"defaultExtraMinor":1.5}`}
		},
		"a negative debt plan extra":    func(ds *Dataset) { ds.KV = map[string]string{"cashflux:debt:config": `{"defaultExtraMinor":-1}`} },
		"a NaN APR":                     func(ds *Dataset) { ds.Accounts[0] = ds.Accounts[0].WithRateAPR(math.NaN()) },
		"an Inf APR":                    func(ds *Dataset) { ds.Accounts[0] = ds.Accounts[0].WithRateAPR(math.Inf(1)) },
		"a negative APR":                func(ds *Dataset) { ds.Accounts[0] = ds.Accounts[0].WithRateAPR(-5) },
		"an extreme APR":                func(ds *Dataset) { ds.Accounts[0] = ds.Accounts[0].WithRateAPR(1_000_000) },
		"a blank credit limit currency": func(ds *Dataset) { ds.Accounts[0].CreditLimit = money.Money{Amount: 5000_00} },
		"a foreign minimum payment":     func(ds *Dataset) { ds.Accounts[0].MinPayment = money.New(100_00, "ZZZ") },
		"a negative payment includes":   func(ds *Dataset) { ds.Accounts[0].PaymentIncludes = new(usd(-100_00)) },
		"a category without an id":      func(ds *Dataset) { ds.Categories[0].ID = "" },
		"a payment that is there twice": func(ds *Dataset) { ds.Transactions = append(ds.Transactions, ds.Transactions[0]) },
	} {
		ds := SampleDataset()
		change(&ds)
		if err := ds.Sound(); !errors.Is(err, ErrContradiction) {
			t.Errorf("%s: %v", name, err)
		}
	}
	// Earlier versions let somebody enter more than there is room for today. Their files stay readable.
	ds := SampleDataset()
	ds.Accounts[0].OpeningBalance.Amount = 50 * money.MaxMinor
	if err := ds.Sound(); err != nil {
		t.Errorf("a large amount: %v", err)
	}
}
