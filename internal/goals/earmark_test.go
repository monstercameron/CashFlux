// SPDX-License-Identifier: MIT

package goals

import (
	"errors"
	"math"
	"testing"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
)

func TestEarmark(t *testing.T) {
	rates := currency.Rates{Base: "USD", Rates: currency.Quotes(map[string]float64{"EUR": 0.8})}
	euro := domain.Account{ID: "euro", Currency: "EUR"}
	goal := domain.Goal{ID: "trip", AccountID: "euro", Allocations: []domain.GoalAllocation{{AccountID: "euro", Amount: money.New(20000, "EUR")}}}

	more, err := rates.Convert(money.New(15000, "USD"), "EUR")
	if err != nil {
		t.Fatal(err)
	}
	got, err := Earmark(goal, euro, money.New(15000, "USD"), rates)
	if err != nil || len(got.Allocations) != 1 || got.Allocations[0].Amount != money.New(20000+more.Amount, "EUR") {
		t.Errorf("got %+v, %v", got.Allocations, err)
	}
	if goal.Allocations[0].Amount.Amount != 20000 {
		t.Error("the goal passed in changed")
	}
	fresh, err := Earmark(domain.Goal{ID: "car", AccountID: "euro"}, euro, money.New(100, "EUR"), rates)
	if err != nil || len(fresh.Allocations) != 1 || fresh.Allocations[0].Amount != money.New(100, "EUR") {
		t.Errorf("got %+v, %v", fresh, err)
	}
	unnamed := domain.Goal{Allocations: []domain.GoalAllocation{{AccountID: "euro", Amount: money.New(math.MaxInt64, "")}}}
	if _, err := Earmark(unnamed, euro, money.New(1, "EUR"), rates); err == nil {
		t.Error("an amount that does not fit was accepted")
	}
	for _, goal := range []domain.Goal{goal, {}} {
		if _, err := Earmark(goal, euro, money.New(1, "XXX"), rates); err == nil {
			t.Error("an amount without an exchange rate was accepted")
		}
	}
}

func TestEarmarkRoom(t *testing.T) {
	rates := currency.Rates{Base: "USD", Rates: currency.Quotes(map[string]float64{"EUR": 0.8})}
	account := domain.Account{ID: "a", Currency: "USD"}
	set := func(amount money.Money) domain.Goal {
		return domain.Goal{ID: "g", Allocations: []domain.GoalAllocation{{AccountID: "a", Amount: amount}, {AccountID: "other", Amount: money.New(9, "XXX")}}}
	}
	for _, tt := range []struct {
		goals []domain.Goal
		want  int64
	}{
		{nil, 1000},
		{[]domain.Goal{set(money.New(300, "")), set(money.New(200, "USD"))}, 500},
		{[]domain.Goal{set(money.New(2000, "USD"))}, 0},
	} {
		if got, err := EarmarkRoom(account, money.New(1000, "USD"), tt.goals, rates); err != nil || got != money.New(tt.want, "USD") {
			t.Errorf("got %v, %v; want %d", got, err, tt.want)
		}
	}
	for _, amount := range []money.Money{money.New(1, "XXX"), money.New(math.MinInt64, "USD")} {
		if _, err := EarmarkRoom(account, money.New(1000, "USD"), []domain.Goal{set(amount)}, rates); err == nil {
			t.Errorf("%v: accepted", amount)
		}
	}
}

// What is offered is worth no more than the room, and one unit more would be.
func TestMostWithin(t *testing.T) {
	rates := currency.Rates{Base: "USD", Rates: currency.Quotes(map[string]float64{"EUR": 0.83, "JPY": 0.0067})}
	for room := int64(0); room < 3000; room += 7 {
		for _, pair := range [][2]string{{"USD", "EUR"}, {"EUR", "USD"}, {"USD", "JPY"}, {"JPY", "EUR"}, {"USD", "USD"}} {
			got, err := MostWithin(money.New(room, pair[0]), pair[1], rates)
			if err != nil {
				t.Fatal(err)
			}
			worth, _ := rates.Convert(got, pair[0])
			if worth.Amount > room {
				t.Errorf("%d %s: %v is worth %v", room, pair[0], got, worth)
			}
		}
	}
	if _, err := MostWithin(money.New(1, "USD"), "XXX", rates); err == nil {
		t.Error("a currency without a rate was accepted")
	}
}

func TestEarmarkAccount(t *testing.T) {
	accounts := []domain.Account{{ID: "a", Currency: "USD"}, {ID: "b"}}
	if got, err := EarmarkAccount(domain.Goal{AccountID: "a"}, accounts); err != nil || got.ID != "a" {
		t.Errorf("got %v, %v", got, err)
	}
	for _, id := range []string{"", "b", "gone"} {
		if _, err := EarmarkAccount(domain.Goal{AccountID: id}, accounts); !errors.Is(err, ErrNoAccount) {
			t.Errorf("%q: %v", id, err)
		}
	}
}
