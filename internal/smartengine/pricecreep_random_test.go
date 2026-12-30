// SPDX-License-Identifier: MIT

package smartengine

import (
	"fmt"
	"math/rand/v2"
	"reflect"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/bills"
	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
)

// TestCreepParityOnRandomHouseholds compares the search with the full scans it replaced: several
// currencies, one without a rate and records without any, refunds, transfers, charges linked to a bill
// or to another one, payees under two names, a time with the date, and charges for a later day.
func TestCreepParityOnRandomHouseholds(t *testing.T) {
	now := time.Date(2026, 6, 15, 21, 0, 0, 0, time.FixedZone("west", -7*3600))
	codes, names, categories := []string{"USD", "USD", "USD", "EUR", "CHF", ""}, []string{"Gym", "Cloud Nine", "Rail", "Max"}, []string{"fit", "soft", ""}
	cadences := []domain.RecurringCadence{domain.CadenceMonthly, domain.CadenceWeekly, domain.CadenceQuarterly, domain.CadenceYearly}
	found := 0
	for seed := range uint64(150) {
		random := rand.New(rand.NewPCG(seed, 319))
		in := Input{Now: now, Base: "USD", Rates: currency.Rates{Base: "USD", Rates: currency.Quotes(map[string]float64{"EUR": 1.1})}}
		for i := range 6 {
			name, cadence := names[random.IntN(len(names))], cadences[random.IntN(len(cadences))]
			r := domain.Recurring{ID: fmt.Sprint("r", 5-i), Label: name, CategoryID: categories[random.IntN(len(categories))], Cadence: cadence,
				Amount: money.New(-int64(300+random.IntN(3000)), codes[random.IntN(len(codes))]), NextDue: time.Date(2026, 6, 1+random.IntN(28), 0, 0, 0, 0, time.UTC)}
			in.Recurring = append(in.Recurring, r)
			day := r.NextDue
			for n := range 9 {
				day = r.DueBefore(day)
				amount := r.Amount.Amount
				if n < 1+random.IntN(5) {
					amount += amount * int64(random.IntN(40)) / 100
				}
				charge := domain.Transaction{ID: fmt.Sprint(i, "-", n), Date: day.Add(time.Duration(random.IntN(30)) * time.Hour), CategoryID: r.CategoryID, Amount: money.New(amount, r.Amount.Currency)}
				switch random.IntN(5) {
				case 0:
					charge.Payee = name + "USA 12"
				case 1:
					charge.Desc = name
				case 2:
					charge.Payee = "Provider Inc"
				case 3:
					charge.Payee, charge.BillAccountID = "Somebody", bills.RecurringBill(fmt.Sprint("r", random.IntN(6)))
				}
				switch random.IntN(12) {
				case 0:
					charge.TransferAccountID = "sav"
				case 1:
					charge.Amount.Amount *= -1
				case 2:
					charge.Amount.Currency = codes[random.IntN(len(codes))]
				}
				in.Transactions = append(in.Transactions, charge)
			}
		}
		for range 20 {
			in.Transactions = append(in.Transactions, domain.Transaction{ID: "x", Date: now.AddDate(0, 0, 5-random.IntN(400)), Payee: names[random.IntN(len(names))],
				CategoryID: categories[random.IntN(len(categories))], Amount: money.New(-int64(random.IntN(4000)), codes[random.IntN(len(codes))])})
		}
		if got, want := DetectCreep(in), detectCreepOld(in); !reflect.DeepEqual(got, want) {
			t.Fatalf("seed %d: DetectCreep\n got %+v\nwant %+v", seed, got, want)
		}
		got, want := CreepInOwnCurrency(in), creepInOwnCurrencyOld(in)
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("seed %d: CreepInOwnCurrency\n got %+v\nwant %+v", seed, got, want)
		}
		found += len(got)
	}
	if found < 20 {
		t.Fatalf("only %d prices rose in all households", found)
	}
}
