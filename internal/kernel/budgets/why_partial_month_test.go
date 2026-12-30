// SPDX-License-Identifier: MIT

package budgets_test

import (
	"fmt"
	"math/rand/v2"
	"reflect"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/budgets"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
)

// Records that begin in the middle of a month say too little about it to compare with. The page left it out,
// but Why compared with it, counted it in the average and explained the budget by it.
func TestWhyComparesWithTheSameEarlierPeriodsAsThePage(t *testing.T) {
	compared, alone := 0, 0
	for seed := range uint64(80) {
		roll := rand.New(rand.NewPCG(seed, 12))
		b := limit("food", 30_000)
		b.Period = []domain.Period{domain.PeriodMonthly, domain.PeriodWeekly, domain.PeriodBiweekly, domain.PeriodSemimonthly}[roll.IntN(4)]
		if b.CategoryID, b.OwnerID = "food", budgets.Shared; roll.IntN(2) == 0 {
			b.EffectiveFrom = date(time.February, 1)
		}
		f := kerneltest.New(t)
		api := budgets.New(f.Kernel)
		kerneltest.Seed(t, f, kernel.Accounts, domain.Account{ID: "checking", Name: "Checking", Currency: "USD"})
		kerneltest.Seed(t, f, kernel.Categories, domain.Category{ID: "food", Name: "Food", Kind: domain.KindExpense})
		kerneltest.Seed(t, f, kernel.Budgets, b)
		first := date(time.February, 1).AddDate(0, 0, roll.IntN(40))
		for day := first; day.Before(date(time.March, 19)); day = day.AddDate(0, 0, 1+roll.IntN(6)) {
			kerneltest.Seed(t, f, kernel.Transactions, spend(fmt.Sprint("t", day.Format(time.DateOnly)), "food", day, 1+roll.Int64N(15_000)))
		}
		onPage := line(t, page(t, api, budgets.View{}), "food")
		why, err := api.Why(t.Context(), "food", time.Time{})
		if err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(onPage.Previous, why.Line.Previous) {
			t.Errorf("seed %d: the page compares with %+v, Why with %+v", seed, onPage.Previous, why.Line.Previous)
		}
		for _, past := range why.Earlier {
			if past.From.Before(first) {
				t.Errorf("seed %d: the records begin on %v, and Why lists the period from %v", seed, first, past.From)
			}
		}
		if (len(why.Earlier) > 0) != (onPage.Previous != nil) {
			t.Errorf("seed %d: Why lists %d earlier periods, the page compares with %+v", seed, len(why.Earlier), onPage.Previous)
		}
		if onPage.Previous == nil {
			if alone++; why.PreviousPayments != 0 || !why.PreviousAverage.IsZero() {
				t.Errorf("seed %d: Why explains it by %d payments of a period that is not known", seed, why.PreviousPayments)
			}
			continue
		}
		compared++
		if past := why.Earlier[0]; past.Limit != onPage.Previous.Limit || past.Spent != onPage.Previous.Spent {
			t.Errorf("seed %d: Why lists %+v, the page compares with %+v", seed, past, *onPage.Previous)
		}
	}
	if compared < 10 || alone < 10 {
		t.Errorf("only %d budgets with a period before and %d without", compared, alone)
	}
}
