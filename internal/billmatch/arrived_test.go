// SPDX-License-Identifier: MIT

package billmatch

import (
	"maps"
	"testing"
	"time"
)

// Pay of $2,150.00 is due on the 4th and the 18th.
func TestArrivedFindsPay(t *testing.T) {
	pay := func(id string, dayOfMonth int) Occurrence {
		return Occurrence{RecurringID: id, DueDate: d(2026, time.December, dayOfMonth), Payee: "Paycheck", CategoryID: "salary", AmountMinor: 2150_00, Currency: "USD"}
	}
	in := func(id string, dayOfMonth int, minor int64) Txn {
		return Txn{ID: id, Date: d(2026, time.December, dayOfMonth), Payee: "ACME INC", AmountMinor: minor, Currency: "USD"}
	}
	with := func(t Txn, change func(*Txn)) Txn { change(&t); return t }
	filed := func(t *Txn) { t.CategoryID = "salary" }
	both := []Occurrence{pay("job", 4), pay("job", 18)}
	const first, second = "job|2026-12-04", "job|2026-12-18"
	for name, c := range map[string]struct {
		incomes []Occurrence
		txns    []Txn
		want    map[string]string
	}{
		"nothing came":                     {both, nil, nil},
		"about the amount":                 {both, []Txn{in("a", 5, 2140_00)}, map[string]string{first: "a"}},
		"its name and any amount":          {both, []Txn{with(in("a", 5, 90_00), func(t *Txn) { t.Payee = "Paycheck Dec" })}, map[string]string{first: "a"}},
		"its name in another currency":     {both, []Txn{with(in("a", 5, 90_00), func(t *Txn) { t.Payee, t.Currency = "paycheck", "EUR" })}, map[string]string{first: "a"}},
		"its category and half of it":      {both, []Txn{with(in("a", 18, 1075_00), filed)}, map[string]string{second: "a"}},
		"its category and less than half":  {both, []Txn{with(in("a", 18, 1074_99), filed)}, nil},
		"another amount and name":          {both, []Txn{in("a", 5, 1500_00)}, nil},
		"the amount in another currency":   {both, []Txn{with(in("a", 5, 2150_00), func(t *Txn) { t.Currency = "EUR" })}, nil},
		"five days late":                   {both, []Txn{in("a", 9, 2150_00)}, nil},
		"four days late and four early":    {both, []Txn{in("a", 8, 2150_00), in("b", 14, 2150_00)}, map[string]string{first: "a", second: "b"}},
		"money that went out":              {both, []Txn{in("a", 4, -2150_00)}, nil},
		"one payment for two jobs":         {[]Occurrence{pay("job", 4), pay("other", 4)}, []Txn{in("a", 4, 2150_00)}, map[string]string{first: "a"}},
		"one that only fits the other job": {[]Occurrence{pay("job", 4), {RecurringID: "side", DueDate: d(2026, time.December, 5), Payee: "Side", AmountMinor: 2150_00, Currency: "USD"}}, []Txn{in("a", 4, 2150_00), with(in("b", 6, 100_00), func(t *Txn) { t.Payee = "Paycheck" })}, map[string]string{first: "b", "side|2026-12-05": "a"}},
	} {
		t.Run(name, func(t *testing.T) {
			if got := Arrived(c.incomes, c.txns); !maps.Equal(got, c.want) {
				t.Errorf("got %v, want %v", got, c.want)
			}
		})
	}
}

func TestTwoPaychecksSameCategoryMatchesByPayeeFirst(t *testing.T) {
	alex := Occurrence{RecurringID: "inc-a", DueDate: d(2026, time.March, 12), Payee: "Alex Paycheck", CategoryID: "pay", AmountMinor: 3000_00, Currency: "USD"}
	sam := Occurrence{RecurringID: "inc-b", DueDate: d(2026, time.March, 12), Payee: "Sam Paycheck", CategoryID: "pay", AmountMinor: 2000_00, Currency: "USD"}
	samDep := Txn{ID: "sam-dep", Date: d(2026, time.March, 12), Payee: "Sam Paycheck", CategoryID: "pay", AmountMinor: 2000_00, Currency: "USD"}
	otherDep := Txn{ID: "other-dep", Date: d(2026, time.March, 12), Payee: "Payroll", CategoryID: "pay", AmountMinor: 2000_00, Currency: "USD"}

	for name, c := range map[string]struct {
		incomes []Occurrence
		txns    []Txn
		want    map[string]string
	}{
		"second earner paycheck stays with second earner": {
			incomes: []Occurrence{alex, sam},
			txns:    []Txn{samDep},
			want:    map[string]string{"inc-b|2026-03-12": "sam-dep"},
		},
		"unrelated same-category deposit does not displace payee match": {
			incomes: []Occurrence{alex, sam},
			txns:    []Txn{samDep, otherDep},
			want:    map[string]string{"inc-a|2026-03-12": "other-dep", "inc-b|2026-03-12": "sam-dep"},
		},
	} {
		t.Run(name, func(t *testing.T) {
			if got := Arrived(c.incomes, c.txns); !maps.Equal(got, c.want) {
				t.Errorf("got %v, want %v", got, c.want)
			}
		})
	}
}
