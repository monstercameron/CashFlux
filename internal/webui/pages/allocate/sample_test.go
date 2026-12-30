// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package allocate_test

import (
	"fmt"
	"maps"
	"strings"
	"testing"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/allocation"
	"github.com/monstercameron/CashFlux/internal/kernel/dashboard"
	"github.com/monstercameron/CashFlux/internal/kernel/goals"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/settings"
	"github.com/monstercameron/CashFlux/internal/store"
	"github.com/monstercameron/CashFlux/internal/webui/webuitest"
)

// sample is the example household of the app in the kernel.
func sample(t *testing.T) (*webuitest.App, allocation.API) {
	t.Helper()
	app := webuitest.New(t)
	data := store.SampleDatasetAt(app.Kernel.Today())
	if _, err := app.Do(t.Context(), kernel.Command{Name: "test.settings", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
		return kernel.PutSettings(tx, settings.Settings{BaseCurrency: data.Settings.BaseCurrency, FXRates: data.Settings.FXRates})
	}}); err != nil {
		t.Fatal(err)
	}
	kerneltest.Seed(t, app.Fixture, kernel.Members, data.Members...)
	kerneltest.Seed(t, app.Fixture, kernel.Categories, data.Categories...)
	kerneltest.Seed(t, app.Fixture, kernel.Accounts, data.Accounts...)
	kerneltest.Seed(t, app.Fixture, kernel.Transactions, data.Transactions...)
	kerneltest.Seed(t, app.Fixture, kernel.Goals, data.Goals...)
	kerneltest.Seed(t, app.Fixture, kernel.Recurring, data.Recurring...)
	kerneltest.Seed(t, app.Fixture, kernel.Earmarks, data.Earmarks...)
	return app, allocation.New(app.Kernel)
}

// asTheRulesSay checks what the page says about the way to split.
func asTheRulesSay(t *testing.T, name string, plan allocation.Plan, split allocation.Split) {
	t.Helper()
	open := "" // the first place that could take more
	for _, place := range plan.Places {
		gets := place.Gets.IsPositive()
		if gets && open != "" && (split == allocation.Order || strings.HasPrefix(open, "step ")) {
			t.Errorf("%s: %s gets %v before %s is full", name, place.Name, *place.Gets, open)
		}
		if !gets && open == "" && split == allocation.Each && !place.InPlan && place.Score > 0 {
			t.Errorf("%s: %s gets nothing, and nothing before it could take more", name, place.Name)
		}
		if place.Full == "" && open == "" {
			open = place.Name
			if place.InPlan {
				open = "step " + open
			}
		}
	}
	if split != allocation.Each || strings.HasPrefix(open, "step ") {
		return
	}
	for _, place := range plan.Places {
		if place.Score > 0 && !place.Gets.IsPositive() {
			t.Errorf("%s: %s gets nothing, although every place gets a part", name, place.Name)
		}
	}
}

// Both ways to split are used. While the next step of Fix my finances takes everything, they come to the
// same.
func TestTheWayToSplitCounts(t *testing.T) {
	_, api := sample(t)
	parts := func(mix string, split allocation.Split) (out map[string]int64) {
		t.Helper()
		form, err := api.Rules(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		form.Rules.Split, form.Rules.MixID = split, mix
		if _, err := api.SetRules(t.Context(), form.Rules); err != nil {
			t.Fatal(err)
		}
		amount := usd(5_000_00)
		plan, err := api.Plan(t.Context(), allocation.Ask{Amount: &amount})
		if err != nil {
			t.Fatal(err)
		}
		out = map[string]int64{}
		for _, place := range plan.Places {
			if !place.Gets.IsZero() {
				out[place.ID] = place.Gets.Amount
			}
		}
		return out
	}
	each, order := parts(allocation.MixBalanced, allocation.Each), parts(allocation.MixBalanced, allocation.Order)
	if len(each) <= len(order) || maps.Equal(each, order) {
		t.Errorf("a bit to each gives %v, one after the other %v", each, order)
	}
	// The first card of the step can take 11,037.35.
	each, order = parts(allocation.MixPlan, allocation.Each), parts(allocation.MixPlan, allocation.Order)
	if len(each) != 1 || !maps.Equal(each, order) {
		t.Errorf("the next step does not take all of it: %v and %v", each, order)
	}
}

// The money is in Joint Checking, which gets none of it. So the list does not offer it, and does not
// count it either: its rows after the first six wait for a button.
func TestTheSourceIsNotListed(t *testing.T) {
	app, api := sample(t)
	plan, err := api.Plan(t.Context(), allocation.Ask{})
	if err != nil {
		t.Fatal(err)
	}
	others := 0
	for _, place := range plan.Places {
		if place.RecordID != plan.Source.AccountID {
			others++
		}
	}
	s := open(t, app, api, "/allocate")
	s.WaitFor("the list without the source", has(s, fmt.Sprintf("All places in their order (%d)", others)))
}

// The page speaks of the same free money as Home and Goals, and every cent of it has one place. What
// is wanted here is worked out by hand from the figures of Home.
func TestTheSumsOfTheExample(t *testing.T) {
	app, api := sample(t)
	board, err := dashboard.New(app.Kernel).Page(t.Context(), dashboard.View{})
	if err != nil {
		t.Fatal(err)
	}
	proposal, err := goals.New(app.Kernel).Proposal(t.Context(), goals.ProposalAsk{})
	if err != nil {
		t.Fatal(err)
	}
	plan, err := api.Plan(t.Context(), allocation.Ask{})
	if err != nil {
		t.Fatal(err)
	}
	home := board.Spendable
	if left := home.Cash.Amount.Amount - home.Overdrawn.Amount.Amount - home.Late.Amount.Amount - home.Bills.Amount.Amount - home.Aside.Amount.Amount - home.Goals.Amount.Amount -
		home.Planned.Amount.Amount - home.Keep.Amount; left <= 0 || plan.Spendable != usd(left) || plan.Spendable != home.Left.Amount {
		t.Errorf("Home leaves %v, its lines %d, and Allocate says %v", home.Left.Amount, left, plan.Spendable)
	}
	// Goals still counts what the goals ask for this month, which Home has taken off.
	if got := proposal.Free.Amount.Amount - home.Goals.Amount.Amount; got != plan.Spendable.Amount {
		t.Errorf("Goals leaves %d after its own part, Allocate says %v", got, plan.Spendable)
	}
	for name, cents := range map[string]int64{"all that is free": plan.Available.Amount, "an uneven amount": 1_234_57, "more than there is": 200_000_01} {
		for _, split := range []allocation.Split{allocation.Each, allocation.Order} {
			for _, mix := range []string{allocation.MixPlan, allocation.MixBalanced, allocation.MixGoals} {
				rules, err := api.Rules(t.Context())
				if err != nil {
					t.Fatal(err)
				}
				rules.Rules.Split, rules.Rules.MixID = split, mix
				if _, err := api.SetRules(t.Context(), rules.Rules); err != nil {
					t.Fatal(err)
				}
				whole := usd(cents)
				plan, err := api.Plan(t.Context(), allocation.Ask{Amount: &whole})
				if err != nil {
					t.Fatal(err)
				}
				sum := plan.Rest.Amount
				for _, place := range plan.Places {
					sum += place.Gets.Amount
					if place.Gets.IsNegative() || place.Lacks != nil && place.Arrives.Amount > place.Lacks.Amount {
						t.Errorf("%s, %s, %s: %s gets %v and lacks %v", name, split, mix, place.Name, *place.Arrives, place.Lacks)
					}
				}
				asTheRulesSay(t, name+", "+string(split)+", "+mix, plan, split)
				if sum != cents || plan.Rest.IsNegative() {
					t.Errorf("%s, %s, %s: the parts and the rest come to %d of %d, the rest is %v", name, split, mix, sum, cents, plan.Rest)
				}
			}
		}
	}
}
