// SPDX-License-Identifier: MIT

package goals

import (
	"errors"
	"fmt"
	"maps"
	"math/rand/v2"
	"reflect"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/money"
)

// place is a goal with an account that has money for it. Without an account the money is not tied to one.
type place struct{ goal, account string }

// setAsideNow is what the goals have in each place, as it is stored.
func setAsideNow(t *testing.T, f *kerneltest.Fixture) map[place]int64 {
	t.Helper()
	out := map[place]int64{}
	for _, g := range kerneltest.All(t, f, kernel.Goals) {
		for _, a := range g.Allocations {
			out[place{g.ID, a.AccountID}] += a.Amount.Amount
		}
		out[place{g.ID, ""}] += g.CurrentAmount.Amount
	}
	maps.DeleteFunc(out, func(_ place, amount int64) bool { return amount == 0 })
	return out
}

// Whatever people do with their goals in whichever order: what a goal has is what was put there and not
// taken out again, no account is asked for more than it holds, a transfer never changes what the household
// owns, every entry agrees with its transfer, and undo puts everything back. A dollar is worth 0.80 euros and
// all amounts are whole, so nothing is rounded.
func TestAnyOrderOfSettingAside(t *testing.T) {
	r := rand.New(rand.NewPCG(328, 1))
	accounts := []string{"checking", "savings", "euro"}
	did := map[string]int{}
	for run := range 25 {
		later := time.Date(2026, time.Month(4+r.IntN(12)), 15, 0, 0, 0, 0, time.UTC)
		two := wish("two", on(2026, 6, 30))
		two.CurrentAmount = usd(60000) // from before anybody said where it is
		f, area := household(t, inSavings(wish("one", later), 1), two, wish("three", time.Time{}))
		withEuroAccount(t, f, 1.25)
		held, worth := balances(t, f)
		worth += held["euro"] / 4
		book := map[place]int64{{"two", ""}: 60000}
		currencyOf := func(account string) string {
			if account == "euro" {
				return "EUR"
			}
			return "USD"
		}
		for step := range 40 {
			id, goal, account := fmt.Sprint("s", step), []string{"one", "two", "three"}[r.IntN(3)], accounts[r.IntN(3)]
			if r.IntN(4) == 0 {
				account = ""
			}
			amount := money.New(100*(1+r.Int64N([]int64{20, 6000}[r.IntN(2)])), currencyOf(account))
			next, before := maps.Clone(book), f.Store.Dump()
			var err error
			var receipt kernel.Receipt
			name := []string{"set aside", "move", "move", "take out", "locate", "take back", "all", "pause"}[r.IntN(8)]
			switch name {
			case "set aside":
				var aside Aside
				aside, err = area.SetAside(t.Context(), SetAside{ID: id, GoalID: goal, AccountID: account, Amount: &amount})
				receipt = aside.Receipt
				next[place{goal, account}] += amount.Amount
			case "move":
				var aside Aside
				aside, err = area.SetAside(t.Context(), SetAside{ID: id, GoalID: goal, AccountID: account, FromID: accounts[r.IntN(3)], Amount: &amount})
				receipt = aside.Receipt
				next[place{goal, account}] += amount.Amount
			case "take out":
				receipt, err = area.TakeOut(t.Context(), TakeOut{ID: id, GoalID: goal, AccountID: account, Amount: &amount})
				next[place{goal, account}] -= amount.Amount
			case "locate":
				if goal = "two"; account == "" {
					account = accounts[r.IntN(3)]
				}
				loose := usd(amount.Amount)
				receipt, err = area.Locate(t.Context(), Locate{ID: id, GoalID: goal, AccountID: account, Amount: &loose})
				next[place{goal, ""}] -= loose.Amount
				if account == "euro" {
					next[place{goal, account}] += loose.Amount * 4 / 5
				} else {
					next[place{goal, account}] += loose.Amount
				}
			case "take back":
				entries := stored(t, f, goal).Contributions
				if len(entries) == 0 {
					continue
				}
				entry := entries[r.IntN(len(entries))]
				receipt, err = area.TakeBack(t.Context(), goal, entry.ID)
				next[place{goal, entry.AccountID}] -= entry.Amount.Amount
			case "all":
				proposal := propose(t, area, ProposalAsk{})
				plan, total := proposal.Plan, int64(0)
				plan.ID = id
				for _, part := range plan.Parts {
					next[place{part.GoalID, part.AccountID}] += part.Amount.Amount
					if total += part.Amount.Amount; part.AccountID == "euro" {
						total += part.Amount.Amount / 4
					}
				}
				if total != proposal.Total.Amount.Amount || total > proposal.Free.Amount.Amount {
					t.Errorf("the parts %+v come to %d; the proposal says %v of %v", plan.Parts, total, proposal.Total, proposal.Free)
				}
				receipt, err = area.SetAsideAll(t.Context(), plan)
			case "pause":
				was := goalNow(t, area, goal)
				if receipt, err = area.Pause(t.Context(), goal, f.Today().AddDate(0, 0, 1+r.IntN(400))); err != nil {
					break
				}
				if _, err = area.Resume(t.Context(), goal); err != nil {
					break
				}
				if now := goalNow(t, area, goal); !reflect.DeepEqual(now.Row, was.Row) {
					t.Errorf("run %d, step %d: a pause that ends at once made\n%+v\nof\n%+v", run, step, now.Row, was.Row)
				}
				did[name]++
				continue
			}
			if invalid := (*kernel.InvalidError)(nil); errors.As(err, &invalid) {
				did["refused"]++
				same(t, "after a refusal", f.Store.Dump(), before)
				continue
			}
			if err != nil {
				t.Fatalf("run %d, step %d, %s: %v", run, step, name, err)
			}
			did[name]++
			maps.DeleteFunc(next, func(_ place, amount int64) bool { return amount == 0 })
			if got := setAsideNow(t, f); !maps.Equal(got, next) {
				t.Fatalf("run %d, step %d, %s of %v for %s in %q: got %v, want %v", run, step, name, amount, goal, account, got, next)
			}
			checkPlaces(t, f, next, worth)
			if receipt.Changed() && r.IntN(3) == 0 {
				did["undo"]++
				if _, err := f.Undo(t.Context(), receipt); err != nil {
					t.Fatal(err)
				}
				same(t, name+" undone", f.Store.Dump(), before)
			} else {
				book = next
			}
			if t.Failed() {
				t.Fatalf("run %d, step %d, %s", run, step, name)
			}
		}
	}
	for _, name := range []string{"set aside", "move", "take out", "locate", "take back", "all", "pause", "refused", "undo"} {
		if did[name] < 10 {
			t.Errorf("%s only happened %d times", name, did[name])
		}
	}
}

func goalNow(t *testing.T, area service, id string) Goal {
	t.Helper()
	g, err := area.Goal(t.Context(), id)
	ok(t, err)
	return g
}

func checkPlaces(t *testing.T, f *kerneltest.Fixture, have map[place]int64, worth int64) {
	t.Helper()
	held, all := balances(t, f)
	if all+held["euro"]/4 != worth {
		t.Errorf("the household owns %d, and %d before", all+held["euro"]/4, worth)
	}
	asked := map[string]int64{}
	for at, amount := range have {
		if asked[at.account] += amount; amount < 0 {
			t.Errorf("%v has %d", at, amount)
		}
	}
	for account, amount := range asked {
		if account != "" && amount > held[account] {
			t.Errorf("%d is set aside in %s, which holds %d", amount, account, held[account])
		}
	}
	transactions := map[string]domain.Transaction{}
	for _, txn := range kerneltest.All(t, f, kernel.Transactions) {
		transactions[txn.ID] = txn
	}
	sides := 0
	for _, g := range kerneltest.All(t, f, kernel.Goals) {
		for _, entry := range g.Contributions {
			if entry.TxnID == "" {
				continue
			}
			out, found := transactions[entry.TxnID], false
			for _, in := range transactions {
				if in.ID != out.ID && in.TransferGroupID == out.TransferGroupID && in.TransferGroupID != "" {
					found = in.AccountID == entry.AccountID && in.Amount == entry.Amount && in.Date.Equal(entry.At) && out.Date.Equal(entry.At)
				}
			}
			if sides += 2; !found || out.TransferAccountID != entry.AccountID || !out.Amount.IsNegative() {
				t.Errorf("the entry %+v does not agree with its transfer %+v", entry, out)
			}
		}
	}
	for _, txn := range transactions {
		if txn.IsTransfer() {
			sides--
		}
	}
	if sides != 0 {
		t.Errorf("%d sides of transfers belong to no entry", -sides)
	}
}
