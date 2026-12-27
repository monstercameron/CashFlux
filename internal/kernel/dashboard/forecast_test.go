// SPDX-License-Identifier: MIT

package dashboard_test

import (
	"slices"
	"testing"

	"github.com/monstercameron/CashFlux/internal/billmatch"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/dashboard"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/money"
)

// The cash of the coming months counts a bill once. One that was paid some days early was taken off again on
// its due date, although the payment was in the balance already.
func TestTheCashAheadCountsAPaidBillOnce(t *testing.T) {
	due := on(3, 25)
	for _, tt := range []struct {
		name string
		pay  func(*testing.T, *kerneltest.Fixture)
		want int64 // in 30 days: 208,000 today less 7,000 entered for next week, and less the bill when it is open
	}{
		{"open", func(*testing.T, *kerneltest.Fixture) {}, 208000 - 7000 - 1500},
		{"marked as paid", func(t *testing.T, f *kerneltest.Fixture) {
			set(t, f, "cashflux:occurrences:paid", `{"recurring:gym|2026-03-25":1}`)
		}, 208000 - 7000},
		{"paid with a transaction", func(t *testing.T, f *kerneltest.Fixture) {
			kerneltest.Seed(t, f, kernel.Transactions, entry("gym-march", on(3, 17), -1500, ""))
			kerneltest.Seed(t, f, kernel.TxnLinks, domain.TxnLink{ID: "billmatch-" + billmatch.Key("gym", due), Kind: domain.TxnLinkBillMatch,
				TxnIDs: []string{"gym-march"}, RecurringID: "gym", OccurrenceDate: due, CreatedAt: on(3, 17)})
		}, 208000 - 1500 - 7000},
	} {
		t.Run(tt.name, func(t *testing.T) {
			f, api := household(t)
			kerneltest.Seed(t, f, kernel.Recurring, domain.Recurring{ID: "gym", Label: "Gym", Amount: usd(-1500), Cadence: domain.CadenceMonthly, NextDue: due, AccountID: "checking"})
			tt.pay(t, f)
			got := load(t, api, march(dashboard.TileForecast)).Tiles.Forecast
			if got.In30.Amount != usd(tt.want) || got.In60.Amount != usd(tt.want-1500) {
				t.Errorf("in 30 days %v and in 60 %v, want %v and %v", got.In30.Amount, got.In60.Amount, usd(tt.want), usd(tt.want-1500))
			}
		})
	}
}

// A bill in another currency used to make the whole tile unreadable.
func TestTheCashAheadConvertsABillAndNamesWhatItCannot(t *testing.T) {
	f, api := household(t)
	bill := func(id string, amount money.Money) domain.Recurring {
		return domain.Recurring{ID: id, Label: id, Amount: amount, Cadence: domain.CadenceYearly, NextDue: on(4, 1), AccountID: "checking"}
	}
	kerneltest.Seed(t, f, kernel.Recurring, bill("server", money.New(-1000, "EUR")), bill("manga", money.New(-900, "JPY")))
	got := load(t, api, march(dashboard.TileForecast)).Tiles.Forecast
	if got == nil {
		t.Fatal("there is no forecast")
	}
	if got.In30.Amount != usd(208000-7000-2000) || !slices.Equal(got.In30.Missing, []string{"JPY"}) || len(got.Today.Missing) != 0 {
		t.Errorf("today %+v, in 30 days %+v", got.Today, got.In30)
	}
}

// A member's forecast includes their own and shared cash accounts, debts and unassigned bills, and
// leaves out another member's accounts and debts.
func TestTheCashAheadForOneMember(t *testing.T) {
	f, api := fresh(t)
	kerneltest.Seed(t, f, kernel.Members, domain.Member{ID: "sam", Name: "Sam"}, domain.Member{ID: "kim", Name: "Kim"})
	samChk, kimChk := account("sam-chk", "USD", 2000_00), account("kim-chk", "USD", 5000_00)
	samChk.OwnerID, kimChk.OwnerID = "sam", "kim"
	samCard, kimCard := account("sam-card", "USD", -1000_00), account("kim-card", "USD", -1000_00)
	samCard.Class, samCard.Type, samCard.OwnerID, samCard.MinPayment, samCard.DueDayOfMonth = domain.ClassLiability, domain.TypeCreditCard, "sam", usd(150_00), 25
	kimCard.Class, kimCard.Type, kimCard.OwnerID, kimCard.MinPayment, kimCard.DueDayOfMonth = domain.ClassLiability, domain.TypeCreditCard, "kim", usd(400_00), 25
	kerneltest.Seed(t, f, kernel.Accounts, samChk, kimChk, samCard, kimCard)
	unassigned := domain.Recurring{ID: "rent", Label: "Rent", Amount: usd(-500_00), Cadence: domain.CadenceMonthly, NextDue: on(3, 28)}
	kimBill := domain.Recurring{ID: "kim-gym", Label: "Gym", Amount: usd(-80_00), Cadence: domain.CadenceMonthly, NextDue: on(3, 28), AccountID: "kim-chk"}
	kerneltest.Seed(t, f, kernel.Recurring, unassigned, kimBill)

	got := home(t, api, "sam", dashboard.TileForecast).Tiles.Forecast
	// Sam starts with $2,000, pays -$150 card min (Mar 25) and -$500 unassigned rent (Mar 28) -> $1,350 in 30 days.
	if got.Accounts != 1 || got.Today.Amount != usd(2000_00) || got.In30.Amount != usd(1350_00) {
		t.Errorf("sam forecast: %+v", got)
	}
}
