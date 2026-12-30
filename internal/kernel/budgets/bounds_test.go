// SPDX-License-Identifier: MIT

package budgets_test

import (
	"errors"
	"math"
	"reflect"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/budgets"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/settings"
)

func wantTooLarge(t *testing.T, name string, f *kerneltest.Fixture, before any, field string, err error) {
	t.Helper()
	var invalid *kernel.InvalidError
	if !errors.As(err, &invalid) || len(invalid.Problems) == 0 ||
		invalid.Problems[0].Code != budgets.ProblemTooLarge || invalid.Problems[0].Field != field {
		t.Errorf("%s: got %v, want %s=%s", name, err, field, budgets.ProblemTooLarge)
	}
	if !reflect.DeepEqual(before, f.Store.Dump()) {
		t.Errorf("%s: refused command mutated store", name)
	}
}

func TestProposalRefusesAmountsAboveMax(t *testing.T) {
	_, api := planned(t)
	april := date(4, 1)
	over := money.MaxMinor + 1
	quad := int64(5_000_000_000_000_000_000)

	for name, tc := range map[string]struct {
		ask   budgets.PlanAsk
		field string
	}{
		"kept existing budget over max":    {budgets.PlanAsk{Day: april, Kept: map[string]money.Money{"food": usd(over)}}, "food"},
		"kept existing budget quadrillion": {budgets.PlanAsk{Day: april, Kept: map[string]money.Money{"food": usd(quad)}}, "food"},
		"kept existing budget MaxInt64":    {budgets.PlanAsk{Day: april, Kept: map[string]money.Money{"food": usd(math.MaxInt64)}}, "food"},
		"kept new category over max":       {budgets.PlanAsk{Day: april, Kept: map[string]money.Money{"pets": usd(over)}}, "pets"},
		"max cap over max":                 {budgets.PlanAsk{Day: april, Max: ptr(usd(over))}, "amount"},
		"max cap MaxInt64":                 {budgets.PlanAsk{Day: april, Max: ptr(usd(math.MaxInt64))}, "amount"},
	} {
		_, err := api.Proposal(t.Context(), tc.ask)
		var invalid *kernel.InvalidError
		if !errors.As(err, &invalid) || len(invalid.Problems) == 0 ||
			invalid.Problems[0].Code != budgets.ProblemTooLarge || invalid.Problems[0].Field != tc.field {
			t.Errorf("%s: got %v, want %s=%s", name, err, tc.field, budgets.ProblemTooLarge)
		}
	}

	// Boundary: MaxMinor is accepted in Kept and Max.
	if _, err := api.Proposal(t.Context(), budgets.PlanAsk{
		Day:  april,
		Kept: map[string]money.Money{"food": usd(money.MaxMinor)},
	}); err != nil {
		t.Fatalf("Proposal at MaxMinor: %v", err)
	}
}

func TestSavePlanRefusesAmountsAboveMax(t *testing.T) {
	f, api := household(t)
	seen := stamps(t, api)
	over := money.MaxMinor + 1
	quad := int64(5_000_000_000_000_000_000)
	april := date(time.April, 1)

	badTarget := draft("travel", 5000)
	badTarget.Target = budgets.Target{Kind: budgets.SetAside, Amount: usd(over)}

	for name, tc := range map[string]struct {
		plan  budgets.Plan
		field string
	}{
		"change over max": {budgets.Plan{Day: april, Changes: []budgets.Change{
			{ID: "groceries-budget", Stamp: seen["groceries-budget"], Amount: usd(45000)},
			{ID: "dining-budget", Stamp: seen["dining-budget"], Amount: usd(over)},
		}}, "amount"},
		"change quadrillion": {budgets.Plan{Day: april, Changes: []budgets.Change{
			{ID: "dining-budget", Stamp: seen["dining-budget"], Amount: usd(quad)},
		}}, "amount"},
		"change MaxInt64": {budgets.Plan{Day: april, Changes: []budgets.Change{
			{ID: "dining-budget", Stamp: seen["dining-budget"], Amount: usd(math.MaxInt64)},
		}}, "amount"},
		"new budget over max":        {budgets.Plan{Day: april, New: []budgets.Draft{draft("travel", over)}}, "amount"},
		"new budget target over max": {budgets.Plan{Day: april, New: []budgets.Draft{badTarget}}, "targetAmount"},
	} {
		before := f.Store.Dump()
		_, err := api.SavePlan(t.Context(), tc.plan)
		wantTooLarge(t, name, f, before, tc.field, err)
	}

	// Boundary: MaxMinor is accepted in both Changes and New (with target at MaxMinor).
	atMax := draft("travel", money.MaxMinor)
	atMax.Target = budgets.Target{Kind: budgets.SetAside, Amount: usd(money.MaxMinor)}
	if _, err := api.SavePlan(t.Context(), budgets.Plan{
		Day:     april,
		New:     []budgets.Draft{atMax},
		Changes: []budgets.Change{{ID: "groceries-budget", Stamp: seen["groceries-budget"], Amount: usd(money.MaxMinor)}},
	}); err != nil {
		t.Fatalf("SavePlan at MaxMinor: %v", err)
	}
}

func TestRaiseAndAdjustAllRefuseAmountsAboveMax(t *testing.T) {
	f, api := household(t)
	over := money.MaxMinor + 1
	quad := int64(5_000_000_000_000_000_000)

	for name, tc := range map[string]budgets.Raise{
		"period over max":         {ID: "groceries-budget", Amount: usd(over)},
		"period quadrillion":      {ID: "groceries-budget", Amount: usd(quad)},
		"period MaxInt64":         {ID: "groceries-budget", Amount: usd(math.MaxInt64)},
		"period result over max":  {ID: "groceries-budget", Amount: usd(money.MaxMinor - 40000 + 1)},
		"forGood over max":        {ID: "dining-budget", Amount: usd(over), ForGood: true},
		"forGood result over max": {ID: "dining-budget", Amount: usd(money.MaxMinor - 20000 + 1), ForGood: true},
	} {
		tc.Stamp = stamps(t, api)[tc.ID]
		before := f.Store.Dump()
		_, err := api.Raise(t.Context(), tc)
		wantTooLarge(t, name, f, before, "amount", err)
	}

	// Boundary: raising to exactly MaxMinor succeeds (period and forGood), then +1 is refused.
	for _, tc := range []struct {
		id      string
		delta   int64
		forGood bool
	}{
		{"groceries-budget", money.MaxMinor - 40000, false},
		{"dining-budget", money.MaxMinor - 20000, true},
	} {
		r := budgets.Raise{ID: tc.id, Stamp: stamps(t, api)[tc.id], Amount: usd(tc.delta), ForGood: tc.forGood}
		if _, err := api.Raise(t.Context(), r); err != nil {
			t.Fatalf("Raise %s to MaxMinor: %v", tc.id, err)
		}
		before := f.Store.Dump()
		r.Stamp, r.Amount = stamps(t, api)[tc.id], usd(1)
		_, err := api.Raise(t.Context(), r)
		wantTooLarge(t, tc.id+" +1 past MaxMinor", f, before, "amount", err)
	}

	// ForGood raise must also respect an existing positive period boost.
	if _, err := api.Raise(t.Context(), budgets.Raise{ID: "fun-budget", Stamp: stamps(t, api)["fun-budget"], Amount: usd(5000)}); err != nil {
		t.Fatal(err)
	}
	before := f.Store.Dump()
	_, err := api.Raise(t.Context(), budgets.Raise{
		ID: "fun-budget", Stamp: stamps(t, api)["fun-budget"], Amount: usd(money.MaxMinor - 10000), ForGood: true,
	})
	wantTooLarge(t, "forGood plus existing boost", f, before, "amount", err)

	// AdjustAll scaling a MaxMinor budget upwards is refused without mutation.
	for _, forGood := range []bool{false, true} {
		before := f.Store.Dump()
		_, err := api.AdjustAll(t.Context(), budgets.Adjustment{Hundredths: 1000, ForGood: forGood, Stamps: stamps(t, api)})
		wantTooLarge(t, "AdjustAll past MaxMinor", f, before, "amount", err)
	}
}

func TestTargetsRefuseAmountsAboveMax(t *testing.T) {
	f, api := household(t)
	kerneltest.Seed(t, f, kernel.Goals, domain.Goal{ID: "trip", Name: "Trip", TargetAmount: usd(50000)})
	over := money.MaxMinor + 1
	quad := int64(5_000_000_000_000_000_000)
	dec := date(time.December, 24)

	for name, target := range map[string]budgets.Target{
		"set-aside over max":    {Kind: budgets.SetAside, Amount: usd(over)},
		"set-aside quadrillion": {Kind: budgets.SetAside, Amount: usd(quad)},
		"set-aside MaxInt64":    {Kind: budgets.SetAside, Amount: usd(math.MaxInt64)},
		"refill-to over max":    {Kind: budgets.RefillTo, Amount: usd(over)},
		"by-date over max":      {Kind: budgets.ByDate, Amount: usd(over), Date: dec},
		"by-date goal over max": {Kind: budgets.ByDate, GoalID: "trip", Amount: usd(over)},
	} {
		d := draft("travel", 5000)
		d.Target = target
		before := f.Store.Dump()
		_, err := api.Add(t.Context(), d)
		wantTooLarge(t, "Add "+name, f, before, "targetAmount", err)
	}

	// Edit also refuses target above MaxMinor.
	e := form(t, api, "fun-budget", time.Time{})
	e.Target = budgets.Target{Kind: budgets.SetAside, Amount: usd(over)}
	before := f.Store.Dump()
	_, err := api.Edit(t.Context(), budgets.Edit{Draft: e.Draft, Stamp: e.Stamp})
	wantTooLarge(t, "Edit target over max", f, before, "targetAmount", err)

	// Boundary: target at MaxMinor is accepted in Add and Edit.
	d := draft("travel", 5000)
	d.Target = budgets.Target{Kind: budgets.SetAside, Amount: usd(money.MaxMinor)}
	if _, err := api.Add(t.Context(), d); err != nil {
		t.Fatalf("Add target at MaxMinor: %v", err)
	}
	e = form(t, api, "fun-budget", time.Time{})
	e.Target = budgets.Target{Kind: budgets.ByDate, Amount: usd(money.MaxMinor), Date: dec}
	if _, err := api.Edit(t.Context(), budgets.Edit{Draft: e.Draft, Stamp: e.Stamp}); err != nil {
		t.Fatalf("Edit target at MaxMinor: %v", err)
	}
}

func TestSavingsCommandsRefuseAmountsAboveMax(t *testing.T) {
	f, api := savers(t)
	kerneltest.Seed(t, f, kernel.Goals, domain.Goal{ID: "trip", Name: "Trip", TargetAmount: usd(50000), CurrentAmount: usd(0)})
	over := money.MaxMinor + 1
	quad := int64(5_000_000_000_000_000_000)

	for name, amt := range map[string]int64{
		"over max":    over,
		"quadrillion": quad,
		"MaxInt64":    math.MaxInt64,
	} {
		for _, forGood := range []bool{false, true} {
			before := f.Store.Dump()
			_, err := api.SetFlexAmount(t.Context(), budgets.FlexAmount{Amount: usd(amt), ForGood: forGood})
			wantTooLarge(t, "SetFlexAmount "+name, f, before, "amount", err)
		}
		before := f.Store.Dump()
		_, err := api.SetMonthlySavings(t.Context(), "b", usd(amt))
		wantTooLarge(t, "SetMonthlySavings "+name, f, before, "amount", err)

		before = f.Store.Dump()
		_, err = api.MatchGoal(t.Context(), "trip", usd(amt))
		wantTooLarge(t, "MatchGoal "+name, f, before, "amount", err)
	}

	// Boundary: MaxMinor is accepted by SetFlexAmount, SetMonthlySavings, and MatchGoal.
	if _, err := api.SetFlexAmount(t.Context(), budgets.FlexAmount{Amount: usd(money.MaxMinor), ForGood: true}); err != nil {
		t.Fatalf("SetFlexAmount at MaxMinor: %v", err)
	}
	if _, err := api.SetFlexAmount(t.Context(), budgets.FlexAmount{Amount: usd(money.MaxMinor), ForGood: false}); err != nil {
		t.Fatalf("SetFlexAmount month at MaxMinor: %v", err)
	}
	if _, err := api.SetMonthlySavings(t.Context(), "b", usd(money.MaxMinor)); err != nil {
		t.Fatalf("SetMonthlySavings at MaxMinor: %v", err)
	}
	if _, err := api.MatchGoal(t.Context(), "trip", usd(money.MaxMinor)); err != nil {
		t.Fatalf("MatchGoal at MaxMinor: %v", err)
	}
}

func TestSpreadSavingsRefusesAmountsAboveMax(t *testing.T) {
	f, api := savers(t)
	over := money.MaxMinor + 1
	quad := int64(5_000_000_000_000_000_000)

	for name, amt := range map[string]int64{
		"over max":    over,
		"quadrillion": quad,
		"MaxInt64":    math.MaxInt64,
	} {
		before := f.Store.Dump()
		_, err := api.SpreadSavings(t.Context(), budgets.Spread{
			Amount:   usd(amt),
			Accounts: []budgets.MonthlySavings{{AccountID: "b", Amount: usd(0)}},
		})
		wantTooLarge(t, "SpreadSavings "+name, f, before, "amount", err)
	}

	// Boundary: spreading MaxMinor into an empty account succeeds.
	if _, err := api.SpreadSavings(t.Context(), budgets.Spread{
		Amount:   usd(money.MaxMinor),
		Accounts: []budgets.MonthlySavings{{AccountID: "b", Amount: usd(0)}},
	}); err != nil {
		t.Fatalf("SpreadSavings at MaxMinor: %v", err)
	}

	// Cumulative overflow: adding 1 more onto a MaxMinor account is refused atomically.
	before := f.Store.Dump()
	_, err := api.SpreadSavings(t.Context(), budgets.Spread{
		Amount: usd(2),
		Accounts: []budgets.MonthlySavings{
			{AccountID: "a", Amount: usd(1000)},
			{AccountID: "b", Amount: usd(money.MaxMinor)},
		},
	})
	wantTooLarge(t, "SpreadSavings cumulative > MaxMinor", f, before, "amount", err)

	// FX conversion exceeding MaxMinor is refused without mutating the store.
	kerneltest.Seed(t, f, kernel.Accounts, domain.Account{ID: "weak", Name: "Weak", Currency: "MXN"})
	if _, err := f.Do(t.Context(), kernel.Command{Name: "test.fx", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
		return kernel.PutSettings(tx, settings.Settings{BaseCurrency: "USD", FXRates: currency.Quotes(map[string]float64{"MXN": 0.05})})
	}}); err != nil {
		t.Fatal(err)
	}
	before = f.Store.Dump()
	_, err = api.SpreadSavings(t.Context(), budgets.Spread{
		Amount:   usd(money.MaxMinor),
		Accounts: []budgets.MonthlySavings{{AccountID: "weak", Amount: money.Zero("MXN")}},
	})
	wantTooLarge(t, "SpreadSavings FX > MaxMinor", f, before, "amount", err)
}

// The history of an amount kept a day in the year 12026, and no page about budgets could be opened after that.
// The page and the year went through periods without end, until there was no memory left.
func TestADayBeyondTheYearsOfAHouseholdIsRefused(t *testing.T) {
	f, api := planned(t)
	before := f.Store.Dump()
	for _, year := range []int{-300, 202, 12026} {
		far := date(4, 1).AddDate(year-2026, 0, 0)
		for name, try := range map[string]func() (kernel.Receipt, error){
			"plan":       func() (kernel.Receipt, error) { return api.SavePlan(t.Context(), budgets.Plan{Day: far}) },
			"start":      func() (kernel.Receipt, error) { return api.StartNow(t.Context(), far) },
			"carry over": func() (kernel.Receipt, error) { return api.StartCarryOver(t.Context(), "food", far) },
			"flexible": func() (kernel.Receipt, error) {
				return api.SetFlexAmount(t.Context(), budgets.FlexAmount{Day: far, Amount: usd(100)})
			},
			"page": func() (kernel.Receipt, error) {
				_, err := api.Page(t.Context(), budgets.View{From: far, To: date(4, 30)})
				return kernel.Receipt{}, err
			},
			"year": func() (kernel.Receipt, error) {
				_, err := api.Year(t.Context(), year, "")
				return kernel.Receipt{}, err
			},
			"proposal": func() (kernel.Receipt, error) {
				_, err := api.Proposal(t.Context(), budgets.PlanAsk{Day: far})
				return kernel.Receipt{}, err
			},
			"leftover": func() (kernel.Receipt, error) { return api.SkipLeftover(t.Context(), "", far) },
		} {
			_, err := try()
			var invalid *kernel.InvalidError
			if !errors.As(err, &invalid) || invalid.Problems[0].Code != kernel.ProblemDay {
				t.Errorf("%s in the year %d: %v", name, year, err)
			}
		}
	}
	if !reflect.DeepEqual(before, f.Store.Dump()) {
		t.Error("a refused day changed something")
	}
}
