// SPDX-License-Identifier: MIT

package rules

import (
	"fmt"
	"math/rand/v2"
	"reflect"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/rules"
	"github.com/monstercameron/CashFlux/internal/settings"
)

// tenYears is a household with rules and payments of ten years: filed and not, split, in two currencies,
// with transfers, and with some on the first day of each stretch that is asked about.
func tenYears(tb testing.TB, count int) *kerneltest.Fixture {
	tb.Helper()
	f := kerneltest.New(tb, func(c *kernel.Config) { c.VerifyReads = false })
	f.Store.Write(tb, "settings", "app", settings.Settings{BaseCurrency: "USD"})
	kerneltest.Seed(tb, f, kernel.Accounts,
		domain.Account{ID: "a", Name: "Everyday", Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "USD"},
		domain.Account{ID: "b", Name: "Old", Class: domain.ClassAsset, Type: domain.TypeSavings, Currency: "USD", Archived: true},
		domain.Account{ID: "c", Name: "Swiss", Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "CHF"})
	var list []domain.Category
	var rs []rules.Rule
	for i := range 12 {
		id := fmt.Sprintf("c%02d", i)
		list = append(list, domain.Category{ID: id, Name: fmt.Sprintf("Category %02d", i), Kind: domain.KindExpense})
		rs = append(rs, rules.Rule{ID: "r-" + id, Match: fmt.Sprintf("shop %02d", i), SetCategoryID: id, Order: i})
	}
	kerneltest.Seed(tb, f, kernel.Categories, list...)
	kerneltest.Seed(tb, f, kernel.Rules, rs...)
	dice, today := rand.New(rand.NewPCG(7, 11)), f.Today()
	firsts := []time.Time{yearAgo(today), yearAgo(today).Add(-time.Second), Past{Since: ThisYear}.first(today), Past{Since: ThisYear}.first(today).AddDate(0, 0, -1), today, today.AddDate(0, 0, 1)}
	var all []domain.Transaction
	for i := range count {
		t := domain.Transaction{ID: fmt.Sprintf("t%05d", i), AccountID: "a", Date: today.AddDate(0, 0, -dice.IntN(3650)), Payee: fmt.Sprintf("SHOP %02d #%d", dice.IntN(20), dice.IntN(4)),
			Amount: money.New(-1-dice.Int64N(9000), "USD"), Reviewed: dice.IntN(4) == 0}
		if i < 5*len(firsts) {
			t.Date = firsts[i%len(firsts)]
		}
		switch dice.IntN(12) {
		case 0:
			t.AccountID, t.Amount.Currency = "c", "CHF"
		case 1:
			t.Splits = []domain.CategorySplit{{CategoryID: "c01", Amount: money.New(-1, "USD")}, {CategoryID: "c02", Amount: money.New(t.Amount.Amount+1, "USD")}}
		case 2:
			back := t
			back.ID, back.AccountID, back.TransferAccountID, back.TransferGroupID, back.Amount.Amount = t.ID+"-to", "b", "a", "g"+t.ID, -t.Amount.Amount
			t.TransferAccountID, t.TransferGroupID = "b", back.TransferGroupID
			all = append(all, back)
		case 3, 4, 5, 6, 7:
			t.CategoryID = fmt.Sprintf("c%02d", dice.IntN(13)) // the last one is gone
		}
		all = append(all, t)
	}
	kerneltest.Seed(tb, f, kernel.Transactions, all...)
	return f
}

// Leaving out the older payments when they are read changes nothing in what is asked about the later ones.
func TestLeavingOutTheOlderOnes(t *testing.T) {
	f := tenYears(t, 1500)
	_, err := kernel.Query(t.Context(), f.Kernel, func(r kernel.Reader) (struct{}, error) {
		all, err := load(r, f.Now(), f.Today())
		if err != nil {
			return struct{}{}, err
		}
		for _, since := range []Since{ThisYear, LastTwelveMonths, ""} {
			first := Past{Since: since}.first(f.Today())
			some, err := loadFrom(r, f.Now(), f.Today(), first)
			if err != nil {
				return struct{}{}, err
			}
			got, want := some.transactions, all.from(first)
			if len(got) == 0 || since != "" && len(got) == len(all.transactions) || !reflect.DeepEqual(got, want) || !reflect.DeepEqual(some.from(first), want) {
				t.Errorf("since %q: %d, want %d of %d", since, len(got), len(want), len(all.transactions))
			}
			for _, how := range []How{Leave, Fill, Change} {
				past := Past{Since: since, How: how}
				if got, want := some.tryPast(past), all.tryPast(past); !reflect.DeepEqual(got, want) || want.Fillable == 0 {
					t.Errorf("since %q, %q: %+v, want %+v", since, how, got, want)
				}
			}
		}
		page, err := service{k: f.Kernel}.Page(t.Context(), View{})
		if err != nil {
			return struct{}{}, err
		}
		want, err := oldPage(r, all, f.Now(), true, View{})
		if err == nil && (len(page.Rules) != 12 || !reflect.DeepEqual(page, want)) {
			t.Errorf("the page is %+v, want %+v", page, want)
		}
		return struct{}{}, err
	})
	if err != nil {
		t.Fatal(err)
	}
}

func BenchmarkTenYears(b *testing.B) {
	f := tenYears(b, 3000)
	s := service{k: f.Kernel}
	b.Run("page", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			if _, err := s.Page(b.Context(), View{}); err != nil {
				b.Fatal(err)
			}
		}
	})
	b.Run("past", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			if _, err := s.TryPast(b.Context(), Past{Since: LastTwelveMonths, How: Fill}); err != nil {
				b.Fatal(err)
			}
		}
	})
}
