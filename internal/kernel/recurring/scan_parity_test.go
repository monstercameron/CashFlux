// SPDX-License-Identifier: MIT

package recurring

import (
	"fmt"
	"math/rand/v2"
	"reflect"
	"testing"

	"github.com/monstercameron/CashFlux/internal/cancelwatch"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/subscriptions"
)

// TestShortScansParity proves that looking only at the charges with the name of an item, and only at
// those after the first cancellation, says the same as looking at all of them.
func TestShortScansParity(t *testing.T) {
	names := []string{"Netflix", "Gym", "CarMax", "Max", " hulu ", "Rent", ""}
	raised, watched := 0, 0
	for seed := range uint64(12) {
		random := rand.New(rand.NewPCG(seed, 319))
		f, _ := setup(t)
		var items []domain.Recurring
		for i, name := range []string{"NETFLIX ", "Gym", "Rent"} {
			items = append(items, bill(fmt.Sprint("r", i), day(4, 1)))
			items[i].Label = name
		}
		kerneltest.Seed(t, f, kernel.Recurring, items...)
		kerneltest.Seed(t, f, kernel.Accounts, yen(money.Zero("JPY")))
		var rows []domain.Transaction
		for i, name := range names {
			price, from := int64(-1000-random.IntN(2000)), []domain.Account{{ID: "chk", Currency: "USD"}, {ID: "chk", Currency: "USD"}, {ID: "eur", Currency: "EUR"}, {ID: "yen", Currency: "JPY"}}[random.IntN(4)]
			rises := 1 + random.IntN(10)
			for month := range 14 {
				amount := price
				if month < rises {
					amount += price / 10
				}
				row := spend(fmt.Sprint(i, "-", month), name, day(3, 28).AddDate(0, -month, -random.IntN(2)), money.New(amount, from.Currency))
				row.AccountID = from.ID
				switch random.IntN(20) {
				case 0:
					row.Amount = row.Amount.Neg()
				case 1:
					row.ExcludeFromReports = true
				}
				rows = append(rows, row)
			}
		}
		kerneltest.Seed(t, f, kernel.Transactions, rows...)
		cancelled := []domain.SubscriptionCancellation{
			{ID: "c1", SubName: "Max", CancelledOn: day(1, 1+random.IntN(28)).AddDate(0, -random.IntN(8), 0)},
			{ID: "c2", SubName: "Hulu", CancelledOn: day(1, 5)}, {ID: "c3", SubName: "Netflix"}, {ID: "c4", CancelledOn: day(1, 1)},
		}
		if _, err := kernel.Query(t.Context(), f.Kernel, func(r kernel.Reader) (int, error) {
			b, err := (service{f.Kernel}).read(r)
			if err != nil {
				return 0, err
			}
			own, all := map[string]bool{}, map[string]bool{}
			for _, item := range b.Items {
				own[subscriptions.ConfirmKey(item.Label)] = true
			}
			for _, name := range names {
				all[subscriptions.ConfirmKey(name)] = true
			}
			got, err := b.risen(own)
			if err != nil {
				return 0, err
			}
			want, err := b.risen(all)
			if err != nil {
				return 0, err
			}
			for name := range own {
				if got[name] != want[name] {
					t.Errorf("seed %d: %q rose by %d, want %d", seed, name, got[name], want[name])
				}
				if want[name] > 0 {
					raised++
				}
			}
			for n := range len(cancelled) + 1 {
				short, full := cancelwatch.Check(cancelled[:n], b.expensesAfter(cancelled[:n]), b.now), cancelwatch.Check(cancelled[:n], b.Transactions, b.now)
				if !reflect.DeepEqual(short, full) {
					t.Errorf("seed %d: %+v, want %+v", seed, short, full)
				}
				for _, s := range full {
					watched += s.ChargesSince
				}
			}
			return 0, nil
		}); err != nil {
			t.Fatal(err)
		}
	}
	if raised < 3 || watched < 20 {
		t.Fatalf("%d prices rose and %d charges came after a cancellation: too few to compare", raised, watched)
	}
}
