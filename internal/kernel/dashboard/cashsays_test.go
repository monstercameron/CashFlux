// SPDX-License-Identifier: MIT

package dashboard_test

import (
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/bills"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/dashboard"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
)

// The household has $2,080.00 on March 18. What the line says first is the first day on which money is missing,
// not the worst one, and without such a day the last one, March 31.
func TestWhatTheCashSaysFirst(t *testing.T) {
	const keep1500 = `{"Amount":150000,"Currency":"USD"}`
	for name, test := range map[string]struct {
		items []domain.Recurring
		keep  string
		says  dashboard.CashSays
		day   time.Time
		left  int64
	}{
		"nothing is due":             {nil, "", dashboard.CashNothingDue, on(3, 31), 208000},
		"nothing is due, but kept":   {nil, `{"Amount":208001,"Currency":"USD"}`, dashboard.CashBelowKeep, on(3, 18), 208000},
		"every bill is covered":      {[]domain.Recurring{repeating("rent", 40000, on(3, 20))}, keep1500, dashboard.CashLasts, on(3, 31), 168000},
		"exactly what is to be kept": {[]domain.Recurring{repeating("rent", 58000, on(3, 20))}, keep1500, dashboard.CashLasts, on(3, 31), 150000},
		"a cent less than that":      {[]domain.Recurring{repeating("rent", 58001, on(3, 20)), repeating("car", 5000, on(3, 25))}, keep1500, dashboard.CashBelowKeep, on(3, 20), 149999},
		"exactly nothing left":       {[]domain.Recurring{repeating("rent", 208000, on(3, 20))}, "", dashboard.CashLasts, on(3, 31), 0},
		"the first day below zero":   {[]domain.Recurring{repeating("rent", 100000, on(3, 20)), repeating("car", 108001, on(3, 24)), repeating("tax", 5000, on(3, 28))}, keep1500, dashboard.CashRunsOut, on(3, 24), -1},
	} {
		t.Run(name, func(t *testing.T) {
			f, api := sample(t)
			kerneltest.Seed(t, f, kernel.Recurring, test.items...)
			if test.keep != "" {
				f.Store.Write(t, "appkv", bills.KeepKey, test.keep)
			}
			line := home(t, api, "").Cash
			if line.Says != test.says || !line.About.Day.Equal(test.day) || line.About.Amount != usd(test.left) {
				t.Errorf("%s about %+v, want %s about %s with %d", line.Says, line.About, test.says, test.day.Format(time.DateOnly), test.left)
			}
		})
	}
}

// One late payment can be paid at once, and two cannot. What a debt asks for is paid by a transfer to it.
func TestTheOnlyLatePayment(t *testing.T) {
	f, api := sample(t)
	kerneltest.Seed(t, f, kernel.Recurring, repeating("rent", 40000, on(3, 20)))
	if late := home(t, api, "").Cash.OnlyLate; late != nil {
		t.Errorf("nothing is late, but %+v", late)
	}
	kerneltest.Seed(t, f, kernel.Recurring, repeating("gym", 3000, on(3, 10)))
	if late := home(t, api, "").Cash.OnlyLate; late == nil || late.RecordID != "recurring:gym" || late.ToDebt || !late.Due.Equal(on(3, 10)) {
		t.Errorf("the gym is late, but %+v", late)
	}
	kerneltest.Seed(t, f, kernel.Recurring, repeating("phone", 2000, on(3, 12)))
	if late := home(t, api, "").Cash.OnlyLate; late != nil {
		t.Errorf("two payments are late, but only %+v", late)
	}
}

// A day of this month that is over can be lower than every day to come. The page must not call the
// lowest day ahead the lowest.
func TestALowerDayBefore(t *testing.T) {
	f, api := sample(t)
	kerneltest.Seed(t, f, kernel.Recurring, repeating("rent", 40000, on(3, 20)))
	if home(t, api, "").Cash.LowerBefore {
		t.Error("no day before was lower")
	}
	kerneltest.Seed(t, f, kernel.Transactions,
		domain.Transaction{ID: "sofa", AccountID: "checking", Date: on(3, 12), Amount: usd(-200000)},
		domain.Transaction{ID: "back", AccountID: "checking", Date: on(3, 14), Amount: usd(200000)})
	if !home(t, api, "").Cash.LowerBefore {
		t.Error("the days after the sofa were lower")
	}
}

// What a card asks for is paid by a transfer to it, unlike a payment that repeats.
func TestWhatADebtAsksForIsPaidByATransfer(t *testing.T) {
	f, api := sample(t)
	card := account("card", "USD", -90000)
	card.Type, card.Class, card.DueDayOfMonth, card.MinPayment = domain.TypeCreditCard, domain.ClassLiability, 20, usd(3500)
	kerneltest.Seed(t, f, kernel.Accounts, card)
	kerneltest.Seed(t, f, kernel.Recurring, repeating("rent", 40000, on(3, 20)))
	page := home(t, api, "", dashboard.TileAttention)
	seen := 0
	for _, need := range page.Needs {
		if need.Kind == dashboard.NeedBill {
			seen++
			if need.ToDebt != (need.RecordID == "card") {
				t.Errorf("need %+v", need)
			}
		}
	}
	for _, move := range page.Cash.Moves {
		seen++
		if move.ToDebt != (move.RecordID == "card") {
			t.Errorf("move %+v", move)
		}
	}
	if seen != 4 {
		t.Errorf("the card and the rent are there %d times, want each as a need and as a payment", seen)
	}
}
