// SPDX-License-Identifier: MIT

package goals

import (
	"strconv"
	"strings"
	"testing"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/goalplan"
	"github.com/monstercameron/CashFlux/internal/leanvectors"
	"github.com/monstercameron/CashFlux/internal/money"
)

var earmarkModelCodes = []string{"USD", "EUR", "JPY", "KWD", "VND", "KRW", "COP"}

func earmarkModelRates(t *testing.T) currency.Rates {
	t.Helper()
	mustRate := func(num, den int64) money.Rate {
		r, err := money.NewRate(num, den)
		if err != nil {
			t.Fatal(err)
		}
		return r
	}
	return currency.Rates{
		Base: "USD",
		Rates: map[string]money.Rate{
			"EUR": mustRate(113, 100),
			"JPY": mustRate(67, 10000),
			"KWD": mustRate(325, 100),
			"VND": mustRate(4, 100000),
			"KRW": mustRate(7, 10000),
			"COP": mustRate(25, 100000),
		},
	}
}

func TestEarmarkRoomAndMostWithinMatchTheProvedModel(t *testing.T) {
	rates := earmarkModelRates(t)
	checkedMost, checkedRoom := 0, 0
	for i, line := range leanvectors.Lines(t, "goal-sharing-convert.tsv") {
		parts := strings.Split(line, "\t")
		v := make([]int64, len(parts))
		for j, p := range parts {
			n, err := strconv.ParseInt(p, 10, 64)
			if err != nil {
				t.Fatalf("line %d col %d: %v", i+1, j+1, err)
			}
			v[j] = n
		}
		switch v[0] {
		case 0:
			fromCode, toCode := earmarkModelCodes[v[1]], earmarkModelCodes[v[2]]
			amount, wantDown, wantBack := v[3], v[5], v[6]
			got, err := MostWithin(money.New(amount, fromCode), toCode, rates)
			if err != nil {
				t.Fatalf("line %d MostWithin(%d %s -> %s): %v", i+1, amount, fromCode, toCode, err)
			}
			if got.Amount != wantDown || got.Currency != toCode {
				t.Fatalf("line %d MostWithin(%d %s -> %s) = %v, want %d %s", i+1, amount, fromCode, toCode, got, wantDown, toCode)
			}
			back, err := rates.Convert(got, fromCode)
			if err != nil || back.Amount != wantBack || back.Amount > amount {
				t.Fatalf("line %d round-trip = %v (%v), want %d (<= %d)", i+1, back, err, wantBack, amount)
			}
			checkedMost++
		case 2:
			bal, e0, e1, e2, going := v[1], v[2], v[3], v[4], v[5]
			hasMissing, wantRoom, wantFree := v[6] == 1, v[7], v[8]
			acct := domain.Account{ID: "a", Currency: "USD"}
			gs := []domain.Goal{
				{ID: "g0", Allocations: []domain.GoalAllocation{{AccountID: "a", Amount: money.New(e0, "USD")}}},
				{ID: "g1", Allocations: []domain.GoalAllocation{{AccountID: "a", Amount: money.New(e1, "USD")}}},
				{ID: "g2", Allocations: []domain.GoalAllocation{{AccountID: "a", Amount: money.New(e2, "USD")}}},
			}
			if !hasMissing {
				gotRoom, err := EarmarkRoom(acct, money.New(bal, "USD"), gs, rates)
				if err != nil || gotRoom.Amount != wantRoom {
					t.Fatalf("line %d EarmarkRoom = %v (%v), want %d", i+1, gotRoom, err, wantRoom)
				}
			} else {
				gs = append(gs, domain.Goal{ID: "g3", Allocations: []domain.GoalAllocation{{AccountID: "a", Amount: money.New(1, "BHD")}}})
				if _, err := EarmarkRoom(acct, money.New(bal, "USD"), gs, rates); err == nil {
					t.Fatalf("line %d EarmarkRoom accepted missing rate BHD", i+1)
				}
			}
			room, err := goalplan.NewRoom(acct, money.New(bal, "USD"), money.New(going, "USD"), gs, rates)
			if err != nil {
				t.Fatalf("line %d NewRoom: %v", i+1, err)
			}
			free, err := room.Free()
			if err != nil || free.Amount != wantFree {
				t.Fatalf("line %d Room.Free = %v (%v), want %d", i+1, free, err, wantFree)
			}
			checkedRoom++
		}
	}
	if checkedMost < 180 || checkedRoom < 40 {
		t.Fatalf("checkedMost=%d checkedRoom=%d", checkedMost, checkedRoom)
	}
}
