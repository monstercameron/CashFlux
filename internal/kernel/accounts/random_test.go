// SPDX-License-Identifier: MIT

package accounts_test

import (
	"encoding/json"
	"errors"
	"fmt"
	"math/rand/v2"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/accounts"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/settings"
)

func withRates(t *testing.T, f *kerneltest.Fixture, rates map[string]float64) {
	t.Helper()
	if _, err := f.Do(t.Context(), kernel.Command{Name: "test.rates", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
		known := settings.Settings{BaseCurrency: "USD"}
		saved, err := json.Marshal(rates)
		if err == nil {
			err = json.Unmarshal(saved, &known.FXRates)
		}
		if err != nil {
			return err
		}
		return kernel.PutSettings(tx, known)
	}}); err != nil {
		t.Fatal(err)
	}
}

// booksSay adds up by itself what each account holds today, as the pages show it: the card keeps what
// is owed as an amount above zero.
func booksSay(t *testing.T, f *kerneltest.Fixture) map[string]int64 {
	t.Helper()
	out, turned := map[string]int64{}, map[string]bool{}
	for _, account := range kerneltest.All(t, f, kernel.Accounts) {
		out[account.ID], turned[account.ID] = account.OpeningBalance.Amount, account.LiabilitySign == domain.LiabilityPositiveOwed
	}
	for _, one := range kerneltest.All(t, f, kernel.Transactions) {
		if one.Date.Before(day(19)) {
			out[one.AccountID] += one.Amount.Amount
		}
	}
	for id := range out {
		if turned[id] {
			out[id] = -out[id]
		}
	}
	return out
}

// TestAnyUseKeepsTheBalancesRight sets balances, moves money, books, reconciles and removes accounts in
// any order. After every step each balance is the opening balance with everything booked since.
func TestAnyUseKeepsTheBalancesRight(t *testing.T) {
	did := map[string]int{}
	for seed := range uint64(40) {
		d := rand.New(rand.NewPCG(seed, 0)) // A failing seed fails again.
		f, api := household(t)
		withRates(t, f, map[string]float64{"EUR": 1.25})
		euro, yen := asset("euro", "Euro", domain.TypeSavings), asset("yen", "Yen", domain.TypeSavings)
		euro.Currency, euro.OpeningBalance = "EUR", money.New(80_00, "EUR")
		yen.Currency, yen.OpeningBalance = "JPY", money.New(5_000, "JPY")
		kerneltest.Seed(t, f, kernel.Accounts, euro, yen, asset("unused", "Unused", domain.TypeSavings))
		ids := []string{"checking", "savings", "spare", "card", "euro", "yen", "unused"}
		for _, id := range ids {
			kerneltest.Seed(t, f, kernel.Recurring, domain.Recurring{ID: "bill-" + id, AccountID: id})
			kerneltest.Seed(t, f, kernel.AccountGroups, domain.AccountGroup{ID: "group-" + id, Name: "Group", AccountIDs: []string{id, "savings"}})
		}
		for step := range 25 {
			f.Clock.Set(kerneltest.Now.Add(time.Duration(step) * time.Minute)) // What was matched before stays apart from what is ticked later.
			use := randomUse{t: t, f: f, api: api, d: d, id: ids[d.IntN(len(ids))], step: fmt.Sprintf("%d-%d", seed, step), balances: booksSay(t, f)}
			use.account = record(t, f, kernel.Accounts, use.id)
			name := []string{"set", "book", "move", "match", "remove"}[d.Int64N(5)]
			if done := map[string]func() bool{"set": use.set, "book": use.book, "move": func() bool { return use.move(ids[d.IntN(len(ids))]) }, "match": use.match, "remove": use.remove}[name](); done {
				did[name]++
			} else {
				did["no "+name]++
			}
			ids = slices.DeleteFunc(ids, func(id string) bool { return !exists(t, f, kernel.Accounts, id) })
			for id, want := range booksSay(t, f) {
				if got, err := api.Balance(t.Context(), id); err != nil || got.Now.Amount != want {
					t.Fatalf("%s, after %s on %s: %s has %v (%v), the ledger %d", use.step, name, use.id, id, got.Now, err, want)
				}
			}
			if t.Failed() {
				t.Fatalf("%s: %s on %s", use.step, name, use.id)
			}
		}
	}
	for _, name := range []string{"set", "book", "move", "no move", "match", "remove", "no remove"} {
		if did[name] < 10 {
			t.Errorf("%q happened %d times: this tests too little", name, did[name])
		}
	}
}

// randomUse is one thing somebody does with an account.
type randomUse struct {
	t        *testing.T
	f        *kerneltest.Fixture
	api      accounts.API
	d        *rand.Rand
	id, step string
	account  domain.Account
	balances map[string]int64
}

// refused checks that a command that did not work said why and changed nothing.
func (u randomUse) refused(err error, before map[string]map[string]string) bool {
	u.t.Helper()
	if err == nil {
		return false
	}
	var invalid *kernel.InvalidError
	if !errors.As(err, &invalid) || !reflect.DeepEqual(before, u.f.Store.Dump()) {
		u.t.Errorf("%v, or something changed", err)
	}
	return true
}

func (u randomUse) set() bool {
	target := money.New(u.d.Int64N(40_000)-20_000, u.account.Currency)
	if _, err := u.api.SetBalance(u.t.Context(), u.id, accounts.BalanceUpdate{EntryID: "set-" + u.step, Target: target, Description: "Correction"}); err != nil {
		u.t.Fatal(err)
	}
	if got := booksSay(u.t, u.f)[u.id]; got != target.Amount {
		u.t.Errorf("the balance is %d, not %v", got, target)
	}
	return true
}

func (u randomUse) book() bool {
	at := day(1 + u.d.IntN(28)) // Some are still to come and do not count yet.
	kerneltest.Seed(u.t, u.f, kernel.Transactions, domain.Transaction{ID: "book-" + u.step, AccountID: u.id, Date: at, Desc: "Shop", Amount: money.New(1+u.d.Int64N(9_000)-4_500, u.account.Currency)})
	return true
}

func (u randomUse) move(to string) bool {
	before := u.f.Store.Dump()
	_, err := u.api.Transfer(u.t.Context(), accounts.Transfer{ID: "move-" + u.step, FromAccountID: u.id, ToAccountID: to, Amount: money.New(100+u.d.Int64N(5_000), u.account.Currency), Description: "Move"})
	if u.refused(err, before) {
		if to != u.id && u.id != "yen" && to != "yen" {
			u.t.Errorf("moving to %s: %v", to, err)
		}
		return false
	}
	// Money that has no exchange rate cannot be moved into another currency as if it were worth the same.
	if (u.id == "yen") != (to == "yen") {
		u.t.Errorf("moved %s to %s without a rate", u.id, to)
	}
	return true
}

// match ticks everything and finishes with what that adds up to, so there is no difference.
func (u randomUse) match() bool {
	look := func() accounts.Reconciliation {
		got, err := u.api.Reconciliation(u.t.Context(), u.id, nil)
		if err != nil {
			u.t.Fatal(err)
		}
		return got
	}
	var open []string
	for _, row := range look().Open {
		open = append(open, row.ID)
	}
	if len(open) > 0 {
		if _, err := u.api.SetCleared(u.t.Context(), u.id, true, open...); err != nil {
			u.t.Fatal(err)
		}
	}
	corrected := slices.ContainsFunc(kerneltest.All(u.t, u.f, kernel.Transactions), func(one domain.Transaction) bool {
		return one.AccountID == u.id && one.IsBalanceCheckpoint()
	})
	cleared := look().Cleared
	if _, err := u.api.FinishReconciliation(u.t.Context(), u.id, accounts.Finish{Statement: accounts.Statement{Balance: &cleared, Day: day(18)}}); err != nil {
		u.t.Fatal(err)
	}
	for id, now := range booksSay(u.t, u.f) {
		// A statement takes the place of the corrections that somebody guessed before.
		if id == u.id && corrected {
			if now != cleared.Amount {
				u.t.Errorf("%s holds %d, and the statement says %v", id, now, cleared)
			}
		} else if now != u.balances[id] {
			u.t.Errorf("matching %s moved %s from %d to %d", u.id, id, u.balances[id], now)
		}
	}
	return true
}

func (u randomUse) remove() bool {
	before := u.f.Store.Dump()
	_, err := u.api.Remove(u.t.Context(), u.id)
	if u.refused(err, before) {
		return false
	}
	for table, rows := range u.f.Store.Dump() {
		for id, raw := range rows {
			if id == u.id || strings.Contains(raw, `"`+u.id+`"`) {
				u.t.Errorf("%s %q still points at %s: %s", table, id, u.id, raw)
			}
		}
	}
	return true
}

// TestAMissingRateIsNamedInAnyMix holds the totals of the page against a sum of its own for households
// with any currencies, of which any have a rate.
func TestAMissingRateIsNamedInAnyMix(t *testing.T) {
	// Every amount is a multiple of four, so converting it never rounds.
	worth := map[string][2]int64{"USD": {1, 1}, "EUR": {2, 1}, "GBP": {1, 2}, "CHF": {1, 4}}
	incomplete := 0
	for seed := range uint64(80) {
		d := rand.New(rand.NewPCG(seed, 0)) // A failing seed fails again.
		f := kerneltest.New(t)
		rates := map[string]float64{}
		for code, rate := range map[string]float64{"EUR": 2, "GBP": .5, "CHF": .25} {
			if d.Int64N(2) == 0 {
				rates[code] = rate
			}
		}
		withRates(t, f, rates)
		sums, missing := map[accounts.SideKind]int64{}, map[accounts.SideKind][]string{}
		for i := range 1 + d.Int64N(9) {
			code := []string{"USD", "EUR", "GBP", "CHF"}[d.Int64N(4)]
			account := asset(fmt.Sprint("a", i), fmt.Sprint("Account ", i), domain.TypeSavings)
			account.Currency, account.OpeningBalance = code, money.New(4*(1+d.Int64N(5_000)), code)
			side := accounts.YouOwn
			if d.Int64N(3) == 0 {
				account.Type, account.Class, account.LiabilitySign, side = domain.TypeLoan, domain.ClassLiability, domain.LiabilityPositiveOwed, accounts.YouOwe
			}
			kerneltest.Seed(t, f, kernel.Accounts, account)
			if _, rated := rates[code]; rated || code == "USD" {
				sums[side] += account.OpeningBalance.Amount * worth[code][0] / worth[code][1]
			} else if !slices.Contains(missing[side], code) {
				missing[side] = append(missing[side], code)
			}
		}
		for _, side := range page(t, accounts.New(f.Kernel), accounts.View{}).Sides {
			slices.Sort(missing[side.Kind])
			if sums[side.Kind] == 0 || side.Total == nil { // every amount is above zero, so nothing had a rate
				if side.Total != nil || sums[side.Kind] != 0 {
					t.Errorf("seed %d, %s: %+v, want %d", seed, side.Kind, side.Total, sums[side.Kind])
				}
				continue
			}
			if side.Total.Amount != usd(sums[side.Kind]) || !slices.Equal(side.Total.Missing, missing[side.Kind]) {
				t.Errorf("seed %d, %s: %+v, want %d without %v", seed, side.Kind, side.Total, sums[side.Kind], missing[side.Kind])
			}
			if !side.Total.Complete() {
				incomplete++
			}
		}
	}
	if incomplete < 20 {
		t.Errorf("only %d totals lack a rate: this tests too little", incomplete)
	}
}
