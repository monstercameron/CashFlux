// SPDX-License-Identifier: MIT

package accounts_test

import (
	"reflect"
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/accounts"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/money"
)

func TestSharesAddUpToTheAnswer(t *testing.T) {
	f, api := wealthy(t)
	apart := in("USD", asset("apart", "Apart", domain.TypeSavings), 9_000_00)
	apart.ExcludeFromNetWorth = true
	kerneltest.Seed(t, f, kernel.Accounts, apart, in("USD", asset("empty", "Empty", domain.TypeCash), 0))
	// Neither the grouping nor a search changes them.
	got := page(t, api, accounts.View{By: accounts.ByBank, Search: "fund"})
	names := func(shares []accounts.Share) (ids []string, sum int64) {
		for _, share := range shares {
			ids = append(ids, share.AccountID)
			if !share.NoRate {
				sum += share.Amount.Amount
			}
			if !share.Amount.IsPositive() {
				t.Errorf("%s is %v", share.AccountID, share.Amount)
			}
		}
		return ids, sum
	}
	own, owned := names(got.Own)
	if want := []string{"fund", "locked", "euro", "held", "savings", "spare", "checking", "visa", "isk"}; !reflect.DeepEqual(own, want) {
		t.Errorf("owned is made of %q, want %q", own, want)
	}
	owe, owes := names(got.Owe)
	if want := []string{"card", "power"}; !reflect.DeepEqual(owe, want) {
		t.Errorf("owed is made of %q, want %q", owe, want)
	}
	if owned != got.Opening.Owned.Amount.Amount || owes != got.Opening.Owed.Amount.Amount {
		t.Errorf("the shares add up to %d and %d, the answer says %+v and %+v", owned, owes, got.Opening.Owned, got.Opening.Owed)
	}
	// 5,000 of 6,246 dollars, and 40 of 140.
	if got.Own[0].Percent != 80 || got.Owe[1].Percent != 29 {
		t.Errorf("the fund is %d%% of what is owned, the power bill %d%% of what is owed", got.Own[0].Percent, got.Owe[1].Percent)
	}
	if last := got.Own[len(got.Own)-1]; !last.NoRate || last.Amount != money.New(84_000, "ISK") {
		t.Errorf("an account without a rate is %+v", last)
	}
}

func TestSharesAddUpToAHundredPercent(t *testing.T) {
	f := kerneltest.New(t)
	kerneltest.Seed(t, f, kernel.Accounts,
		asset("a", "A", domain.TypeChecking), asset("b", "B", domain.TypeSavings), asset("c", "C", domain.TypeCash))
	confirmed := asset("d", "D", domain.TypeCash)
	confirmed.OpeningBalance, confirmed.BalanceAsOf = usd(1), kerneltest.Now
	kerneltest.Seed(t, f, kernel.Accounts, confirmed)
	got := page(t, accounts.New(f.Kernel), accounts.View{})
	var percents []int
	for _, share := range got.Own {
		percents = append(percents, share.Percent)
		if want := share.AccountID != "d"; share.Old != want {
			t.Errorf("%s needs confirming: %v, want %v", share.AccountID, share.Old, want)
		}
	}
	if want := []int{34, 33, 33, 0}; !reflect.DeepEqual(percents, want) {
		t.Errorf("three equal parts are %v%%, want %v%%", percents, want)
	}
	if got.Owe != nil {
		t.Errorf("something is owed: %+v", got.Owe)
	}
}

func TestRowsTellHowTheBalanceMoved(t *testing.T) {
	f := kerneltest.New(t)
	kerneltest.Seed(t, f, kernel.Accounts,
		asset("checking", "Checking", domain.TypeChecking), // 100 at first
		in("USD", debt("card", "Card", domain.TypeCreditCard, domain.LiabilityNegativeOwed), -100_00),
		asset("quiet", "Quiet", domain.TypeSavings))
	kerneltest.Seed(t, f, kernel.Transactions,
		domain.Transaction{ID: "pay", AccountID: "checking", Date: day(2), Amount: usd(50_00), Desc: "Pay"},
		domain.Transaction{ID: "rent", AccountID: "checking", Date: day(11), Amount: usd(-30_00), Desc: "Rent"},
		domain.Transaction{ID: "later", AccountID: "checking", Date: day(25), Amount: usd(-5_00), Desc: "Later"},
		domain.Transaction{ID: "food", AccountID: "card", Date: day(12), Amount: usd(-20_00), Desc: "Food"})
	got := page(t, accounts.New(f.Kernel), accounts.View{By: accounts.ByKind})
	past := map[string][]accounts.DayBalance{}
	for _, side := range got.Sides {
		for _, group := range side.Groups {
			for _, row := range group.Rows {
				past[row.AccountID] = row.Past
				if n := len(row.Past); n > 0 && row.Past[n-1].Amount != *row.Amount {
					t.Errorf("%s ends at %v and holds %v", row.AccountID, row.Past[n-1].Amount, *row.Amount)
				}
			}
		}
	}
	// One balance a week, back from Wednesday the 18th to the first booking.
	if want := []accounts.DayBalance{{Day: day(4), Amount: usd(150_00)}, {Day: day(11), Amount: usd(120_00)}, {Day: day(18), Amount: usd(120_00)}}; !reflect.DeepEqual(past["checking"], want) {
		t.Errorf("checking went %v, want %v", past["checking"], want)
	}
	// What is owed is positive on its side.
	if want := []accounts.DayBalance{{Day: day(18), Amount: usd(120_00)}}; !reflect.DeepEqual(past["card"], want) {
		t.Errorf("the card went %v, want %v", past["card"], want)
	}
	if past["quiet"] != nil {
		t.Errorf("an account nothing is known about went %v", past["quiet"])
	}
}
