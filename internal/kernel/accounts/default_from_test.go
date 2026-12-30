// SPDX-License-Identifier: MIT

package accounts_test

import (
	"testing"

	"github.com/monstercameron/CashFlux/internal/accountkind"
	"github.com/monstercameron/CashFlux/internal/kernel/accounts"
	"github.com/monstercameron/CashFlux/internal/money"
)

func TestTransferFormSourceFor(t *testing.T) {
	usd := money.New(1000, "USD")
	eur := money.New(1000, "EUR")
	form := accounts.TransferForm{
		Accounts: []accounts.TransferChoice{
			{AccountID: "card", Kind: accountkind.Cards, Balance: &usd},
			{AccountID: "eur-cash", Kind: accountkind.Cash, Balance: &eur},
			{AccountID: "to", Kind: accountkind.Cash, Balance: &usd},
			{AccountID: "usd-cash", Kind: accountkind.Cash, Balance: &usd},
		},
	}
	if got := form.SourceFor("to", money.Zero("USD")).AccountID; got != "usd-cash" {
		t.Fatalf("SourceFor = %q, want usd-cash", got)
	}
	if got := form.SourceFor("to", money.Zero("GBP")).AccountID; got != "" {
		t.Fatalf("SourceFor(GBP) = %q, want empty", got)
	}
	// Moving $15 to an overdrawn account was proposed from one that has $10, which was overdrawn afterwards.
	for amount, want := range map[int64]string{1000: "usd-cash", 1001: "", 1500: ""} {
		if got := form.SourceFor("to", money.New(amount, "USD")).AccountID; got != want {
			t.Errorf("SourceFor for %d = %q, want %q", amount, got, want)
		}
	}
}

// "None of your cash accounts has €24.90" was said beside one with thousands of dollars and a saved rate.
func TestTransferSourceInAnotherCurrency(t *testing.T) {
	rate := func(num, den int64) money.Rate {
		r, err := money.NewRate(num, den)
		if err != nil {
			t.Fatal(err)
		}
		return r
	}
	dollars := func(amount int64, costs money.Rate) accounts.TransferChoice {
		return accounts.TransferChoice{AccountID: "usd", Kind: accountkind.Cash, Balance: new(money.New(amount, "USD")), Costs: costs}
	}
	home := func(amount int64) accounts.TransferChoice {
		return accounts.TransferChoice{AccountID: "eur", Kind: accountkind.Cash, Balance: new(money.New(amount, "EUR")), Costs: rate(1, 1)}
	}
	for name, c := range map[string]struct {
		from []accounts.TransferChoice
		want accounts.TransferSource
	}{
		"exchanged and rounded up":         {[]accounts.TransferChoice{dollars(2690, rate(108, 100))}, accounts.TransferSource{AccountID: "usd", Sends: money.New(2690, "USD")}},
		"a cent too little":                {[]accounts.TransferChoice{dollars(2689, rate(108, 100))}, accounts.TransferSource{}},
		"the same currency first":          {[]accounts.TransferChoice{dollars(9000, rate(108, 100)), home(2490)}, accounts.TransferSource{AccountID: "eur", Sends: money.New(2490, "EUR")}},
		"the same currency has too little": {[]accounts.TransferChoice{home(2489), dollars(9000, rate(108, 100))}, accounts.TransferSource{AccountID: "usd", Sends: money.New(2690, "USD")}},
		"no rate":                          {[]accounts.TransferChoice{home(2489), dollars(9000, money.Rate{})}, accounts.TransferSource{Unsure: true}},
		"too large to work out":            {[]accounts.TransferChoice{dollars(9000, rate(1<<62, 1))}, accounts.TransferSource{}},
	} {
		if got := (accounts.TransferForm{Accounts: c.from}).SourceFor("to", money.New(2490, "EUR")); got != c.want {
			t.Errorf("%s: %+v, want %+v", name, got, c.want)
		}
	}
}
