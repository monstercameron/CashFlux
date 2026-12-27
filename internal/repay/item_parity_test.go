// SPDX-License-Identifier: MIT

package repay

import (
	"cmp"
	"fmt"
	"math/rand/v2"
	"reflect"
	"slices"
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
)

// referenceItem is Household.Item as it was, counting the debts that are alike before the items.
func referenceItem(h Household, account domain.Account) (domain.Recurring, bool) {
	if !hasBill(account) {
		return domain.Recurring{}, false
	}
	before := 0
	for _, other := range h.Accounts {
		if hasBill(other) && other.ID < account.ID && other.DueDayOfMonth == account.DueDayOfMonth && other.MinPayment.Currency == account.MinPayment.Currency && least(other) == least(account) {
			before++
		}
	}
	var alike []domain.Recurring
	for _, item := range h.Items {
		if stands(&item, &account) {
			alike = append(alike, item)
		}
	}
	slices.SortFunc(alike, func(a, b domain.Recurring) int { return cmp.Compare(a.ID, b.ID) })
	if before >= len(alike) {
		return domain.Recurring{}, false
	}
	return alike[before], true
}

func TestItemParity(t *testing.T) {
	found := 0
	for seed := range uint64(200) {
		random := rand.New(rand.NewPCG(seed, 319))
		amount := func() money.Money {
			return money.New(int64(random.IntN(3))*1000, []string{"USD", "USD", "EUR"}[random.IntN(3)])
		}
		h := Household{}
		for i := range 8 {
			h.Accounts = append(h.Accounts, domain.Account{ID: fmt.Sprint("a", 7-i), Class: []domain.AccountClass{domain.ClassLiability, domain.ClassLiability, domain.ClassAsset}[random.IntN(3)],
				DueDayOfMonth: 5 * random.IntN(3), MinPayment: amount(), Archived: random.IntN(8) == 0})
			h.Items = append(h.Items, domain.Recurring{ID: fmt.Sprint("i", random.IntN(100)), Label: fmt.Sprint(i), Amount: amount().Neg(), Paused: random.IntN(8) == 0,
				Cadence: []domain.RecurringCadence{domain.CadenceMonthly, domain.CadenceMonthly, domain.CadenceWeekly}[random.IntN(3)], NextDue: day(2026, 3, 5*(1+random.IntN(2)))})
		}
		for _, account := range h.Accounts {
			got, ok := h.Item(account)
			want, known := referenceItem(h, account)
			if ok != known || !reflect.DeepEqual(got, want) {
				t.Fatalf("seed %d, %s: %+v %v, want %+v %v", seed, account.ID, got, ok, want, known)
			}
			if ok {
				found++
			}
		}
	}
	if found < 50 {
		t.Fatalf("only %d debts had an item", found)
	}
}
