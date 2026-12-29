// SPDX-License-Identifier: MIT

package networth_test

import (
	"testing"

	"github.com/monstercameron/CashFlux/internal/kernel/networth"
	"github.com/monstercameron/CashFlux/internal/money"
)

func TestChangeTurn(t *testing.T) {
	cases := []struct {
		name string
		way  networth.Way
		acc  networth.Account
		want string
	}{
		{"started window", networth.Started, networth.Account{Move: money.New(100, "USD")}, "now"},
		{"unchanged", networth.Up, networth.Account{Move: money.New(0, "USD")}, "same"},
		{"asset crossed from negative", networth.Up, networth.Account{Owed: false, Start: money.New(-50, "USD"), Move: money.New(100, "USD")}, "crossed"},
		{"asset went up", networth.Up, networth.Account{Owed: false, Start: money.New(50, "USD"), Move: money.New(100, "USD")}, "up"},
		{"asset went down", networth.Down, networth.Account{Owed: false, Start: money.New(200, "USD"), Move: money.New(-50, "USD")}, "down"},
		{"debt grew (went up)", networth.Down, networth.Account{Owed: true, Start: money.New(-100, "USD"), Move: money.New(-20, "USD")}, "up"},
		{"debt shrank (went down)", networth.Up, networth.Account{Owed: true, Start: money.New(-100, "USD"), Move: money.New(20, "USD")}, "down"},
	}
	for _, tc := range cases {
		if got := (networth.Change{Way: tc.way}).Turn(tc.acc); got != tc.want {
			t.Errorf("%s: Turn() = %q, want %q", tc.name, got, tc.want)
		}
	}
}

func TestAccountInFavor(t *testing.T) {
	cases := []struct {
		name string
		acc  networth.Account
		want bool
	}{
		{"card in favor", networth.Account{Debt: true, Owed: false, Worth: money.New(100, "USD")}, true},
		{"debt at zero", networth.Account{Debt: true, Owed: false, Worth: money.New(0, "USD")}, false},
		{"debt owed", networth.Account{Debt: true, Owed: true, Worth: money.New(100, "USD")}, false},
		{"asset", networth.Account{Debt: false, Owed: false, Worth: money.New(100, "USD")}, false},
		{"unrated debt in favor", networth.Account{Debt: true, Owed: false, LeftOut: networth.NoRate, Held: money.New(50, "EUR")}, true},
		{"unrated debt at zero", networth.Account{Debt: true, Owed: false, LeftOut: networth.NoRate, Held: money.New(0, "EUR")}, false},
	}
	for _, tc := range cases {
		if got := tc.acc.InFavor(); got != tc.want {
			t.Errorf("%s: InFavor() = %v, want %v", tc.name, got, tc.want)
		}
	}
}
