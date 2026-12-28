// SPDX-License-Identifier: MIT

package allocation

import (
	"slices"
	"testing"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/settings"
)

func (h home) trial(t *testing.T, ask Ask, place string) Trial {
	t.Helper()
	out, err := h.Trial(t.Context(), ask, place)
	ok(t, err)
	return out
}

func amounts(tr Trial) []int64 {
	var out []int64
	for _, s := range tr.Stops {
		out = append(out, s.Amount.Amount)
	}
	return out
}

// Every stop is the plan that somebody gets who chooses the amount, down to the stamp that Share asks
// for, and nothing is chosen that cannot be shared out.
func TestATrialIsThePlanOfEveryAmount(t *testing.T) {
	h, ask := start(t)
	ask.Fixed = map[string]money.Money{"goal:trip": usd(1000), "account:visa": usd(1)}
	before := h.Store.Dump()
	for _, place := range []string{"account:visa", "goal:trip"} {
		tr := h.trial(t, ask, place)
		others := map[string]money.Money{}
		for id, amount := range ask.Fixed {
			if id != place {
				others[id] = amount
			}
		}
		now := h.plan(t, Ask{Amount: ask.Amount, Fixed: others})
		if got := *find(t, now, place).Gets; tr.PlaceID != place || tr.Stops[tr.Now].Amount != got {
			t.Errorf("%s: now %v, and the plan gives %v", place, tr.Stops[tr.Now].Amount, got)
		}
		list := amounts(tr)
		if list[0] != 0 || !slices.IsSorted(list) || len(slices.Compact(slices.Clone(list))) != len(list) || len(list) > mostSteps+3 {
			t.Errorf("%s: stops at %v", place, list)
		}
		for _, stop := range tr.Stops {
			others[place] = stop.Amount
			same(t, place+" at "+stop.Amount.String(), stop.Plan, h.plan(t, Ask{Amount: ask.Amount, Fixed: others}))
			if stop.Plan.Over != nil || !stop.Plan.CanShare || *find(t, stop.Plan, place).Gets != stop.Amount {
				t.Errorf("%s at %v: over %v, can share %v", place, stop.Amount, stop.Plan.Over, stop.Plan.CanShare)
			}
		}
	}
	same(t, "the amounts of the caller", ask.Fixed, map[string]money.Money{"goal:trip": usd(1000), "account:visa": usd(1)})
	same(t, "what is stored", h.Store.Dump(), before)
	stop := h.trial(t, ask, "account:visa").Stops[3]
	if _, err := h.Share(t.Context(), Share{ID: "s", Ask: Ask{Amount: ask.Amount, Fixed: map[string]money.Money{"goal:trip": usd(1000), "account:visa": stop.Amount}}, Stamp: stop.Plan.Stamp}); err != nil {
		t.Errorf("share a stop: %v", err)
	}
}

func TestWhereTheStopsAre(t *testing.T) {
	h, ask := start(t)
	upTo := func(top, step int64) (out []int64) {
		for n := int64(0); n <= top; n += step {
			out = append(out, n)
		}
		return out
	}
	// The debt takes 20.00 at the most, and gets all of it now.
	debt := h.trial(t, ask, "account:visa")
	same(t, "the debt", amounts(debt), upTo(2000, 100))
	same(t, "now", debt.Now, 20)
	// 40.00 are chosen for the other one, so 10.00 are left.
	ask.Fixed = map[string]money.Money{"goal:trip": usd(4000)}
	same(t, "what others leave", amounts(h.trial(t, ask, "account:visa")), upTo(1000, 100))
	// The goal gets 29.94 of 49.94 now, between two round amounts.
	trip := h.trial(t, Ask{Amount: some(4994)}, "goal:trip")
	if trip.Stops[trip.Now].Amount != usd(2994) || trip.Now != 30 || trip.Stops[31].Amount != usd(3000) || len(trip.Stops) != 52 {
		t.Errorf("the goal: now %d of %v", trip.Now, amounts(trip))
	}
	// 123.45 in steps of 5.00, and exactly all of it.
	h = household(t, []domain.Account{holds("checking", domain.TypeChecking, usd(50000)), holds("saver", domain.TypeSavings, usd(0), earns(4))})
	last := amounts(h.trial(t, Ask{Amount: some(12345)}, "account:saver"))
	if last[1] != 500 || last[len(last)-1] != 12345 || last[len(last)-2] != 12000 {
		t.Errorf("an amount that is not round: %v", last)
	}
}

func TestWhenThereIsNothingToTry(t *testing.T) {
	h, ask := start(t)
	for name, c := range map[string]struct {
		ask   Ask
		place string
	}{
		"no amount":              {Ask{}, "goal:trip"},
		"an unknown place":       {ask, "goal:gone"},
		"others take everything": {Ask{Amount: some(5000), Fixed: map[string]money.Money{"goal:trip": usd(5000)}}, "account:visa"},
		"others take more":       {Ask{Amount: some(3000), Fixed: map[string]money.Money{"goal:trip": usd(5000)}}, "account:visa"},
	} {
		if tr := h.trial(t, c.ask, c.place); tr.Stops != nil || tr.Now != 0 || tr.PlaceID != c.place {
			t.Errorf("%s: %v", name, amounts(tr))
		}
	}
	if _, err := h.Trial(t.Context(), Ask{Amount: some(5000), Fixed: map[string]money.Money{"a": usd(1<<63 - 1), "b": usd(1<<63 - 1), "c": usd(5)}}, "goal:trip"); err == nil {
		t.Error("amounts that do not fit are no error")
	}
}

// Yen have no smaller unit, and a place that is behind an exchange rate takes no more than it lacks.
func TestStopsInOtherCurrencies(t *testing.T) {
	h := household(t, []domain.Account{holds("checking", domain.TypeChecking, usd(50000)), owes("carte", money.New(-1000, "EUR"), 20)})
	tr := h.trial(t, Ask{Amount: some(5000)}, "account:carte") // ten euros are twenty dollars
	if last := tr.Stops[len(tr.Stops)-1]; last.Amount != usd(2000) || *find(t, last.Plan, "account:carte").Arrives != money.New(1000, "EUR") {
		t.Errorf("the most is %v", last.Amount)
	}
	same(t, "what makes a dollar", tr.Stops[0].Plan.Whole, int64(100))
	yen := household(t, []domain.Account{holds("bank", domain.TypeChecking, money.New(50000, "JPY")), owes("card", money.New(-1000, "JPY"), 20)})
	do(t, yen.Fixture, func(tx *kernel.Tx) error {
		return kernel.PutSettings(tx, settings.Settings{BaseCurrency: "JPY"})
	})
	plan, err := yen.Plan(t.Context(), Ask{FromAccountID: "bank", Amount: &money.Money{Amount: 60, Currency: "JPY"}})
	if err != nil {
		t.Fatal(err)
	}
	same(t, "what makes a yen", plan.Whole, int64(1))
	same(t, "steps of one yen", stops(7, 60, currency.Units(nil).Whole("JPY"))[:6], []int64{0, 2, 4, 6, 7, 8})
}

func TestSomebodyWhoMayOnlyLookCanTry(t *testing.T) {
	h, ask := start(t)
	h.Identity.Become(domain.RoleViewer)
	for _, stop := range h.trial(t, ask, "goal:trip").Stops {
		if stop.Plan.CanShare || stop.Plan.CanEdit {
			t.Fatalf("at %v they can share", stop.Amount)
		}
	}
}
