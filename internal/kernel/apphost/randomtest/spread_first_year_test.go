// SPDX-License-Identifier: MIT

package randomtest

import (
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/budgets"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/kernel/recurring"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/smoothing"
)

// TestSpreadBillFirstYearCatchUp checks the owner's rule for the first cycle of a spread bill:
// $1,200.00 added Oct 5, due Nov 20 -> October $600.00, November $600.00, December and later $100.00.
func TestSpreadBillFirstYearCatchUp(t *testing.T) {
	for _, method := range []budgets.Method{budgets.ZeroBased, budgets.Simple, budgets.Envelope, budgets.Flex} {
		t.Run(string(method), func(t *testing.T) {
			f, bAPI, rAPI, _, _ := spreadFixture(t, in2026(time.October, 5))
			if _, err := bAPI.SetMethod(t.Context(), method); err != nil {
				t.Fatal(err)
			}
			if _, err := bAPI.SetPoolLeftover(t.Context(), method == budgets.ZeroBased); err != nil {
				t.Fatal(err)
			}
			if _, err := rAPI.Add(t.Context(), recurring.Draft{
				ID: "ins", Name: "Insurance", Amount: usd(-120000), Cadence: domain.CadenceYearly,
				NextDue: in2026(time.November, 20), AccountID: "chk", CategoryID: "home", SetAside: true,
			}); err != nil {
				t.Fatal(err)
			}
			f.Clock.Set(in2026(time.December, 28).Add(12 * time.Hour))
			if method == budgets.Flex {
				// In Flex, check the non-monthly pool accrual for October and November.
				kerneltest.Seed(t, f, kernel.Categories, domain.Category{ID: "home", Name: "Home", Kind: domain.KindExpense, CategoryClass: domain.ClassNonMonthly})
				oct, err := bAPI.Page(t.Context(), budgets.View{From: in2026(time.October, 1), To: in2026(time.October, 31)})
				if err != nil {
					t.Fatal(err)
				}
				if oct.Pool == nil || len(oct.Pool.SetAside) == 0 || oct.Pool.SetAside[0].Monthly != usd(60000) {
					t.Fatalf("Flex Oct set-aside = %+v, want $600.00", oct.Pool)
				}
				return
			}
			// September (before Oct 5): $0. October: $600. November: $600. December: $100 (running -> BillsDue).
			for _, c := range []struct {
				month time.Month
				aside int64
			}{{time.September, 0}, {time.October, 60000}, {time.November, 60000}} {
				p, err := bAPI.Page(t.Context(), budgets.View{From: in2026(c.month, 1), To: in2026(c.month+1, 0)})
				if err != nil {
					t.Fatal(err)
				}
				if got := budgetLine(t, p, "home").SetAside; got != usd(c.aside) {
					t.Errorf("%s %s set-aside %v, want %d", method, c.month, got, c.aside)
				}
			}
			dec, err := bAPI.Page(t.Context(), budgets.View{From: in2026(time.December, 1), To: in2026(time.December, 31)})
			if err != nil {
				t.Fatal(err)
			}
			if got := budgetLine(t, dec, "home").BillsDue.Amount; got != usd(10000) {
				t.Errorf("%s December billsDue %v, want $100.00", method, got)
			}
		})
	}

	t.Run("odd cents and weekly/quarterly budgets add up exactly", func(t *testing.T) {
		began := in2026(time.September, 5)
		due := in2026(time.November, 20)
		amt := money.New(100000, "USD") // $1,000.00 over 3 months = $333.34 + $333.33 + $333.33
		// Bills are negative expenses; Recurring.Smooths ignores positive (income) items.
		fund, err := smoothing.FundOf(domain.Recurring{Amount: money.New(-amt.Amount, amt.Currency), Cadence: domain.CadenceYearly, SmoothIntoBudgets: true, CreatedAt: began, FirstDue: due, NextDue: due},
			time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC), func(asked money.Money) (int64, error) { return asked.Abs().Amount, nil })
		if err != nil {
			t.Fatal(err)
		}
		var sum int64
		for _, m := range []struct {
			month time.Month
			want  int64
		}{{time.September, 33334}, {time.October, 33333}, {time.November, 33333}} {
			got, err := fund.In(in2026(m.month, 1), in2026(m.month+1, 1), nil)
			if err != nil {
				t.Fatal(err)
			}
			if got.Amount != m.want {
				t.Errorf("%s = %d, want %d", m.month, got.Amount, m.want)
			}
			sum += got.Amount
		}
		if sum != amt.Amount {
			t.Fatalf("monthly sum = %d, want %d", sum, amt.Amount)
		}
		// Quarterly Q4 [Oct 1, Jan 1): Oct ($333.33) + Nov ($333.33) + Dec ($1,000/12 = $83.33) = $749.99.
		q4, err := fund.In(in2026(time.October, 1), time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC), nil)
		if err != nil {
			t.Fatal(err)
		}
		dec, err := smoothing.SetAside(amt, domain.CadenceYearly, in2026(time.December, 1), time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC))
		if err != nil {
			t.Fatal(err)
		}
		if q4.Amount != 33333+33333+dec.Amount {
			t.Errorf("Q4 = %d, want %d", q4.Amount, 33333+33333+dec.Amount)
		}
		// Weekly slices across [Sep 1, Dec 1) add up to the exact $1,000.00.
		var wSum int64
		for d := in2026(time.September, 1); d.Before(in2026(time.December, 1)); d = d.AddDate(0, 0, 7) {
			end := d.AddDate(0, 0, 7)
			if end.After(in2026(time.December, 1)) {
				end = in2026(time.December, 1)
			}
			part, err := fund.In(d, end, nil)
			if err != nil {
				t.Fatal(err)
			}
			wSum += part.Amount
		}
		if wSum != amt.Amount {
			t.Errorf("weekly sum = %d, want %d", wSum, amt.Amount)
		}
	})
}
