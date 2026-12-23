// SPDX-License-Identifier: MIT

package planning

import (
	"fmt"
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/money"
)

// The rows of the largest payments and the line for the others are all that comes in and goes out.
func TestTheLargestPaymentsAndTheOthersAddUp(t *testing.T) {
	euros := func(id string, minor int64, on int) domain.Recurring {
		out := item(id, 0, day(3, on))
		out.Amount, out.AccountID = money.New(minor, "EUR"), "eur"
		return out
	}
	few := []domain.Recurring{item("pay", 90000, day(3, 25)), item("rent", -50000, day(3, 10)), item("tv", -1999, day(3, 20)), euros("phone", -1333, 22)}
	many := append([]domain.Recurring{item("side", 7777, day(3, 28)), euros("club", 3333, 19), item("car", -20001, day(4, 2)), item("gym", -4999, day(3, 18)),
		euros("train", -4567, 30), item("water", -3005, day(3, 21))}, few...)
	for name, c := range map[string]struct {
		items   []domain.Recurring
		in, out [3]int // how many are left over in 30, 60 and 90 days
	}{
		"few":  {items: few},
		"many": {items: many, in: [3]int{1, 2, 3}, out: [3]int{4, 8, 12}},
	} {
		f, api := setup(t, account("chk", domain.TypeChecking, usd(900000)), account("eur", domain.TypeSavings, money.New(500000, "EUR")))
		kerneltest.Seed(t, f, kernel.Recurring, c.items...)
		for i, days := range []int{30, 60, 90} {
			t.Run(fmt.Sprintf("%s in %d days", name, days), func(t *testing.T) {
				got := must(api.Cash(t.Context(), days))(t)
				in, out, count := int64(0), int64(0), 0
				add := func(minor int64, times int) {
					count += times
					if minor > 0 {
						in += minor
					} else {
						out -= minor
					}
				}
				for _, group := range got.Grouped {
					add(group.Amount.Amount*int64(len(group.Days)), len(group.Days))
				}
				for sum, want := range map[*CashSum]int{got.Others.In: c.in[i], got.Others.Out: c.out[i]} {
					if sum == nil {
						continue
					}
					if add(sum.Amount.Amount, sum.Count); sum.Count != want || sum.Amount.Currency != "USD" {
						t.Errorf("%d others with %v, want %d", sum.Count, sum.Amount, want)
					}
				}
				if (got.Others.In == nil) != (c.in[i] == 0) || (got.Others.Out == nil) != (c.out[i] == 0) {
					t.Errorf("others %+v", got.Others)
				}
				if usd(in) != got.In.Amount || usd(out) != got.Out.Amount || count != len(got.Moves) || len(got.Grouped) > mostMoves {
					t.Errorf("%d payments bring %d and take %d, want %v and %v", count, in, out, got.In.Amount, got.Out.Amount)
				}
			})
		}
	}
}
