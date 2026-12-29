// SPDX-License-Identifier: MIT

package budgets_test

import (
	"errors"
	"fmt"
	"reflect"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/budgeting"
	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/budgets"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/settings"
)

// limits returns what each budget may spend in the month, raises and moves included.
func limits(t *testing.T, f *kerneltest.Fixture, month time.Month) map[string]int64 {
	t.Helper()
	out := map[string]int64{}
	for _, b := range kerneltest.All(t, f, kernel.Budgets) {
		start, _ := budgeting.PeriodRangeAnchored(b.Period, date(month, 10), time.Sunday, time.Time{})
		base, err := budgeting.BudgetBaseAt(b, start)
		if err != nil {
			t.Fatal(err)
		}
		out[b.ID] = base.Amount + b.PeriodBoosts[start.Format(time.DateOnly)]
	}
	return out
}

func stamps(t *testing.T, api budgets.API) map[string]kernel.Stamp {
	t.Helper()
	forms, err := api.Forms(t.Context(), time.Time{})
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]kernel.Stamp{}
	for _, form := range forms {
		out[form.ID] = form.Stamp
	}
	return out
}

func check(t *testing.T, got, want map[string]int64) {
	t.Helper()
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
}

func TestSavePlanIsAllOrNothing(t *testing.T) {
	f, api := household(t)
	seen := stamps(t, api)
	plan := budgets.Plan{Day: date(time.April, 1), New: []budgets.Draft{draft("travel", 7000)}, Changes: []budgets.Change{
		{ID: "groceries-budget", Stamp: seen["groceries-budget"], Amount: usd(45000)},
		{ID: "dining-budget", Stamp: "old", Amount: usd(0)},
	}}
	before := f.Store.Dump()
	if _, err := api.SavePlan(t.Context(), plan); !errors.Is(err, kernel.ErrConflict) || !reflect.DeepEqual(before, f.Store.Dump()) {
		t.Fatalf("one outdated budget: got %v, or something was saved", err)
	}
	plan.Changes[1].Stamp = seen["dining-budget"]
	receipt, err := api.SavePlan(t.Context(), plan)
	if err != nil {
		t.Fatal(err)
	}
	check(t, limits(t, f, time.March), map[string]int64{"groceries-budget": 40000, "dining-budget": 20000, "fun-budget": 10000, "travel-budget": 0})
	check(t, limits(t, f, time.April), map[string]int64{"groceries-budget": 45000, "dining-budget": 0, "fun-budget": 10000, "travel-budget": 7000})
	if _, err := api.SavePlan(t.Context(), plan); !errors.Is(err, kernel.ErrConflict) {
		t.Errorf("a second submit: got %v, want ErrConflict", err)
	}
	if _, err := f.Undo(t.Context(), receipt); err != nil || !reflect.DeepEqual(before, f.Store.Dump()) {
		t.Errorf("undo did not restore everything: %v", err)
	}
}

func TestSavePlanForNextYear(t *testing.T) {
	f, api := household(t)
	travel := draft("travel", 300000)
	travel.Period, travel.Day = budgets.Yearly, date(time.January, 1)
	if _, err := api.Add(t.Context(), travel); err != nil {
		t.Fatal(err)
	}
	next := date(time.January, 1).AddDate(1, 0, 0)
	stamp := stamps(t, api)["travel-budget"]
	if _, err := api.SavePlan(t.Context(), budgets.Plan{Day: next, Changes: []budgets.Change{{ID: "travel-budget", Stamp: stamp, Amount: usd(240000)}}}); err != nil {
		t.Fatal(err)
	}
	if this, following := form(t, api, "travel-budget", date(time.December, 5)), form(t, api, "travel-budget", next); this.Amount != usd(300000) || following.Amount != usd(240000) {
		t.Errorf("got %v and %v", this.Amount, following.Amount)
	}
	if len(kerneltest.All(t, f, kernel.Budgets)) != 4 {
		t.Error("the plan added a budget")
	}
}

func TestSavePlanCountsMoreCategories(t *testing.T) {
	f, api := household(t)
	stamp := stamps(t, api)["fun-budget"]
	change := budgets.Change{ID: "fun-budget", Stamp: stamp, Amount: usd(10000), AlsoCountIDs: []string{"travel"}}
	if _, err := api.SavePlan(t.Context(), budgets.Plan{Changes: []budgets.Change{change}}); err != nil {
		t.Fatal(err)
	}
	b := stored(t, f, "fun-budget")
	if !reflect.DeepEqual(b.TrackedCategoryIDs(), []string{"fun", "travel"}) || b.Limit.Amount != 10000 {
		t.Errorf("got %+v", b)
	}
	for want, change := range map[string]budgets.Change{
		budgets.ProblemAmount:   {Amount: usd(-1)},
		budgets.ProblemCurrency: {Amount: money.New(1, "EUR")},
		budgets.ProblemCategory: {Amount: usd(1), AlsoCountIDs: []string{"gone"}},
	} {
		change.ID, change.Stamp = "fun-budget", stamps(t, api)["fun-budget"]
		if _, err := api.SavePlan(t.Context(), budgets.Plan{Changes: []budgets.Change{change}}); !reflect.DeepEqual(codes(err), []string{want}) {
			t.Errorf("got %v, want %s", err, want)
		}
	}
}

func TestAdjustAll(t *testing.T) {
	for _, forGood := range []bool{false, true} {
		t.Run(fmt.Sprint(forGood), func(t *testing.T) {
			f, api := household(t)
			april := form(t, api, "fun-budget", date(time.April, 1))
			april.Amount = usd(30000)
			if _, err := api.Edit(t.Context(), budgets.Edit{Draft: april.Draft, Stamp: april.Stamp}); err != nil {
				t.Fatal(err)
			}
			adjustment := budgets.Adjustment{Hundredths: 1050, ForGood: forGood, Stamps: stamps(t, api)}
			got, err := api.AdjustAll(t.Context(), adjustment)
			if err != nil || got.Budgets != 3 {
				t.Fatalf("got %d, %v", got.Budgets, err)
			}
			check(t, limits(t, f, time.March), map[string]int64{"groceries-budget": 44200, "dining-budget": 22100, "fun-budget": 11050})
			// The old code wrote March's amount over the one planned for April.
			april30000 := map[string]int64{"groceries-budget": 40000, "dining-budget": 20000, "fun-budget": 30000}
			if forGood {
				april30000 = map[string]int64{"groceries-budget": 44200, "dining-budget": 22100, "fun-budget": 11050}
			}
			check(t, limits(t, f, time.April), april30000)
			if _, err := api.AdjustAll(t.Context(), adjustment); !errors.Is(err, kernel.ErrConflict) {
				t.Errorf("a second submit: got %v, want ErrConflict", err)
			}
		})
	}
	_, api := household(t)
	for _, hundredths := range []int{0, budgeting.AdjustMinPct*100 - 1, budgeting.AdjustMaxPct*100 + 1} {
		if _, err := api.AdjustAll(t.Context(), budgets.Adjustment{Hundredths: hundredths}); !reflect.DeepEqual(codes(err), []string{budgets.ProblemPercent}) {
			t.Errorf("%d: got %v", hundredths, err)
		}
	}
	empty := kerneltest.New(t)
	if _, err := budgets.New(empty.Kernel).AdjustAll(t.Context(), budgets.Adjustment{Hundredths: 100}); !reflect.DeepEqual(codes(err), []string{budgets.ProblemNothingLeft}) {
		t.Errorf("no budgets: got %v", err)
	}
}

func TestRaiseAndCopyRaises(t *testing.T) {
	f, api := household(t)
	raise := budgets.Raise{ID: "fun-budget", Stamp: stamps(t, api)["fun-budget"], Amount: usd(2500)}
	if _, err := api.Raise(t.Context(), raise); err != nil {
		t.Fatal(err)
	}
	if _, err := api.Raise(t.Context(), raise); !errors.Is(err, kernel.ErrConflict) {
		t.Errorf("a second submit: got %v, want ErrConflict", err)
	}
	raise = budgets.Raise{ID: "groceries-budget", Stamp: stamps(t, api)["groceries-budget"], Amount: usd(1000), ForGood: true}
	if _, err := api.Raise(t.Context(), raise); err != nil {
		t.Fatal(err)
	}
	check(t, limits(t, f, time.March), map[string]int64{"groceries-budget": 41000, "dining-budget": 20000, "fun-budget": 12500})
	check(t, limits(t, f, time.April), map[string]int64{"groceries-budget": 41000, "dining-budget": 20000, "fun-budget": 10000})
	if receipt, err := api.CopyRaises(t.Context(), time.Time{}, []string{"groceries-budget"}); err != nil || receipt.Changed() {
		t.Errorf("another budget changed: %v", err)
	}
	for range 2 { // the second time changes nothing more
		if _, err := api.CopyRaises(t.Context(), time.Time{}, []string{"fun-budget"}); err != nil {
			t.Fatal(err)
		}
		check(t, limits(t, f, time.April), map[string]int64{"groceries-budget": 41000, "dining-budget": 20000, "fun-budget": 12500})
	}
	for want, amount := range map[string]money.Money{budgets.ProblemAmount: usd(0), budgets.ProblemCurrency: money.New(5, "EUR")} {
		raise.Stamp, raise.Amount = stamps(t, api)["groceries-budget"], amount
		if _, err := api.Raise(t.Context(), raise); !reflect.DeepEqual(codes(err), []string{want}) {
			t.Errorf("got %v, want %s", err, want)
		}
	}
}

func TestTrackingOnlyExcludedFromRaiseCopyRaisesAndCoverSource(t *testing.T) {
	watch := limit("watch", 10000)
	watch.TrackingOnly = true
	watch, err := watch.WithPeriodBoostChecked(date(time.March, 1), 2500)
	if err != nil {
		t.Fatal(err)
	}
	f, api := small(t, limit("food", 40000), watch)
	before := f.Store.Dump()

	// Raise must refuse tracking-only budgets (they have no limit to raise).
	st := stamps(t, api)
	if _, err := api.Raise(t.Context(), budgets.Raise{ID: "watch", Stamp: st["watch"], Amount: usd(1000)}); !reflect.DeepEqual(codes(err), []string{budgets.ProblemSource}) {
		t.Fatalf("Raise(tracking-only) = %v, want %s", err, budgets.ProblemSource)
	}

	// Closing must not offer to copy a top-up on a tracking-only budget, and CopyRaises must skip it.
	closing, err := api.Closing(t.Context(), date(time.March, 20), "")
	if err != nil {
		t.Fatal(err)
	}
	if len(closing.Raises) != 0 {
		t.Fatalf("Closing.Raises included tracking-only budget: %+v", closing.Raises)
	}
	if receipt, err := api.CopyRaises(t.Context(), date(time.March, 20), []string{"watch"}); err != nil || receipt.Changed() {
		t.Fatalf("CopyRaises(tracking-only) changed=%v err=%v, want false/nil", receipt.Changed(), err)
	}

	// Cover from a tracking-only source must refuse with ProblemSource.
	if _, err := api.Cover(t.Context(), budgets.Cover{
		Moves: []budgets.Move{{ToID: "food", Stamp: st["food"], From: map[string]money.Money{"watch": usd(1000)}}},
	}); !reflect.DeepEqual(codes(err), []string{budgets.ProblemSource}) {
		t.Fatalf("Cover(from tracking-only) = %v, want %s", err, budgets.ProblemSource)
	}
	if !reflect.DeepEqual(before, f.Store.Dump()) {
		t.Fatal("refused tracking-only operations mutated store")
	}
}

func TestRelease(t *testing.T) {
	f, api := household(t)
	seen := stamps(t, api)
	if _, err := api.Release(t.Context(), "groceries-budget", seen["groceries-budget"], time.Time{}); err != nil {
		t.Fatal(err)
	}
	check(t, limits(t, f, time.March), map[string]int64{"groceries-budget": 15000, "dining-budget": 20000, "fun-budget": 10000})
	check(t, limits(t, f, time.April), map[string]int64{"groceries-budget": 40000, "dining-budget": 20000, "fun-budget": 10000})
	if _, err := api.Release(t.Context(), "dining-budget", seen["dining-budget"], time.Time{}); !reflect.DeepEqual(codes(err), []string{budgets.ProblemNothingLeft}) {
		t.Errorf("an overspent budget: got %v", err)
	}
	kerneltest.Seed(t, f, kernel.Accounts, domain.Account{ID: "yen", Name: "Yen", Currency: "JPY"})
	kerneltest.Seed(t, f, kernel.Transactions, domain.Transaction{ID: "yen", Date: date(time.March, 2), CategoryID: "fun", AccountID: "yen", Amount: money.New(-500, "JPY")})
	if _, err := api.Release(t.Context(), "fun-budget", seen["fun-budget"], time.Time{}); !reflect.DeepEqual(codes(err), []string{budgets.ProblemUnavailable}) {
		t.Errorf("spending without a rate: got %v", err)
	}
}

func TestCoverProblems(t *testing.T) {
	f, api := household(t)
	saving := draft("travel", 9000)
	saving.Saving = true
	if _, err := api.Add(t.Context(), saving); err != nil {
		t.Fatal(err)
	}
	carrying := form(t, api, "fun-budget", time.Time{})
	carrying.CarryOver = true
	if _, err := api.Edit(t.Context(), budgets.Edit{Draft: carrying.Draft, Stamp: carrying.Stamp}); err != nil {
		t.Fatal(err)
	}
	from := func(id string, amount money.Money) map[string]money.Money { return map[string]money.Money{id: amount} }
	for name, test := range map[string]struct {
		move budgets.Move
		want string
	}{
		"no source":            {budgets.Move{ToID: "dining-budget"}, budgets.ProblemSource},
		"both kinds of source": {budgets.Move{ToID: "dining-budget", From: from("fun-budget", usd(1)), FromNext: usd(1)}, budgets.ProblemSource},
		"itself":               {budgets.Move{ToID: "dining-budget", From: from("dining-budget", usd(1))}, budgets.ProblemSource},
		"unknown source":       {budgets.Move{ToID: "dining-budget", From: from("gone", usd(1))}, budgets.ProblemSource},
		"from savings":         {budgets.Move{ToID: "dining-budget", From: from("travel-budget", usd(1))}, budgets.ProblemSource},
		"to savings":           {budgets.Move{ToID: "travel-budget", From: from("fun-budget", usd(1))}, budgets.ProblemSource},
		"nothing":              {budgets.Move{ToID: "dining-budget", From: from("fun-budget", usd(0))}, budgets.ProblemAmount},
		"other currency":       {budgets.Move{ToID: "dining-budget", From: from("fun-budget", money.New(1, "EUR"))}, budgets.ProblemCurrency},
		"too much":             {budgets.Move{ToID: "dining-budget", From: from("fun-budget", usd(10001))}, budgets.ProblemSourceShort},
		"next, carrying":       {budgets.Move{ToID: "fun-budget", FromNext: usd(1)}, budgets.ProblemFromNext},
		"next, negative":       {budgets.Move{ToID: "dining-budget", FromNext: usd(-1)}, budgets.ProblemAmount},
		"next, other currency": {budgets.Move{ToID: "dining-budget", FromNext: money.New(1, "EUR")}, budgets.ProblemCurrency},
		"next, too much":       {budgets.Move{ToID: "dining-budget", FromNext: usd(20001)}, budgets.ProblemNextShort},
	} {
		t.Run(name, func(t *testing.T) {
			before := f.Store.Dump()
			test.move.Stamp = stamps(t, api)[test.move.ToID]
			_, err := api.Cover(t.Context(), budgets.Cover{Moves: []budgets.Move{test.move}})
			if !reflect.DeepEqual(codes(err), []string{test.want}) || !reflect.DeepEqual(before, f.Store.Dump()) {
				t.Errorf("got %v, want %s and no change", err, test.want)
			}
		})
	}
}

func TestCoverForGoodAndFromNextPeriod(t *testing.T) {
	f, api := household(t)
	seen := stamps(t, api)
	next := budgets.Cover{Moves: []budgets.Move{{ToID: "dining-budget", Stamp: seen["dining-budget"], FromNext: usd(6000)}}}
	if _, err := api.Cover(t.Context(), next); err != nil {
		t.Fatal(err)
	}
	check(t, limits(t, f, time.March), map[string]int64{"groceries-budget": 40000, "dining-budget": 26000, "fun-budget": 10000})
	check(t, limits(t, f, time.April), map[string]int64{"groceries-budget": 40000, "dining-budget": 14000, "fun-budget": 10000})
	good := budgets.Cover{ForGood: true, Moves: []budgets.Move{{ToID: "fun-budget", Stamp: seen["fun-budget"], From: map[string]money.Money{"groceries-budget": usd(5000)}}}}
	if _, err := api.Cover(t.Context(), good); err != nil {
		t.Fatal(err)
	}
	check(t, limits(t, f, time.February), map[string]int64{"groceries-budget": 40000, "dining-budget": 20000, "fun-budget": 10000})
	check(t, limits(t, f, time.June), map[string]int64{"groceries-budget": 35000, "dining-budget": 20000, "fun-budget": 15000})
	if _, err := api.Cover(t.Context(), good); !errors.Is(err, kernel.ErrConflict) {
		t.Errorf("a second submit: got %v, want ErrConflict", err)
	}
}

// Moving money between budgets never changes the total, whatever is moved, and a set of moves of
// which one cannot be done does nothing.
func TestCoversKeepTheTotal(t *testing.T) {
	state := uint64(1)
	random := func(n int64) int64 {
		state = state*6364136223846793005 + 1442695040888963407
		return int64(state>>33) % n
	}
	ids := []string{"groceries-budget", "dining-budget", "fun-budget"}
	done, refused := 0, 0
	for range 150 {
		f, api := household(t)
		seen, before, dump := stamps(t, api), limits(t, f, time.March), f.Store.Dump()
		cover := budgets.Cover{ForGood: random(2) == 0}
		for range 1 + random(3) {
			to := int(random(int64(len(ids))))
			from := map[string]money.Money{ids[(to+1)%3]: usd(1 + random(12000))}
			if random(2) == 0 {
				from[ids[(to+2)%3]] = usd(1 + random(6000))
			}
			cover.Moves = append(cover.Moves, budgets.Move{ToID: ids[to], Stamp: seen[ids[to]], From: from})
		}
		receipt, err := api.Cover(t.Context(), cover)
		if err != nil {
			refused++
			if codes(err) == nil || !reflect.DeepEqual(dump, f.Store.Dump()) {
				t.Fatalf("%+v: %v, or something changed", cover, err)
			}
			continue
		}
		done++
		want := map[string]int64{}
		for id, amount := range before {
			want[id] = amount
		}
		for _, move := range cover.Moves {
			for id, amount := range move.From {
				want[id] -= amount.Amount
				want[move.ToID] += amount.Amount
			}
		}
		check(t, limits(t, f, time.March), want)
		if _, err := f.Undo(t.Context(), receipt); err != nil || !reflect.DeepEqual(dump, f.Store.Dump()) {
			t.Fatalf("undo did not restore everything: %v", err)
		}
	}
	if done < 20 || refused < 20 {
		t.Errorf("%d done and %d refused: the amounts test too little", done, refused)
	}
}

func TestStandingCovers(t *testing.T) {
	f, api := household(t)
	set := func(id string, cover domain.RecurringCover) {
		b := stored(t, f, id)
		b.RecurringCover = &cover
		kerneltest.Seed(t, f, kernel.Budgets, b)
	}
	set("dining-budget", domain.RecurringCover{AmountMinor: 6000, Sources: []domain.CoverShare{{BudgetID: "groceries-budget", Weight: 1}, {BudgetID: "fun-budget", Weight: 1}}})
	set("fun-budget", domain.RecurringCover{AmountMinor: 6000, Sources: []domain.CoverShare{{BudgetID: "gone", Weight: 1}}})
	receipt, err := api.ApplyStandingCovers(t.Context())
	if err != nil || len(receipt.Notices) != 1 || receipt.Notices[0].Code != budgets.NoticeStandingCover {
		t.Fatalf("got %+v, %v", receipt.Notices, err)
	}
	after := map[string]int64{"groceries-budget": 37000, "dining-budget": 26000, "fun-budget": 7000}
	check(t, limits(t, f, time.March), after)
	if again, err := api.ApplyStandingCovers(t.Context()); err != nil || again.Changed() {
		t.Errorf("the cover was done twice in one period: %v", err)
	}
	check(t, limits(t, f, time.March), after)
	f.Clock.Set(time.Date(2026, 4, 2, 12, 0, 0, 0, time.UTC))
	if _, err := api.ApplyStandingCovers(t.Context()); err != nil {
		t.Fatal(err)
	}
	check(t, limits(t, f, time.April), after)
}

func TestStandingCoverFormulaSettlesTheFinishedPeriod(t *testing.T) {
	f, api := household(t)
	b := stored(t, f, "dining-budget")
	b.RecurringCover = &domain.RecurringCover{AmountFormula: "overspend", Sources: []domain.CoverShare{{BudgetID: "fun-budget", Weight: 1}}}
	b.PeriodBoosts = map[string]int64{"2026-02-01": 2000}
	kerneltest.Seed(t, f, kernel.Budgets, b)
	kerneltest.Seed(t, f, kernel.Transactions, spend("feb", "dining", date(time.February, 11), 25000))
	for range 2 { // the second time finds nothing left to do
		if receipt, err := api.ApplyStandingCovers(t.Context()); err != nil || len(receipt.Notices) != 0 {
			t.Fatalf("got %+v, %v", receipt.Notices, err)
		}
		// February had 200.00 and 20.00 extra, and 250.00 was spent.
		check(t, limits(t, f, time.February), map[string]int64{"groceries-budget": 40000, "dining-budget": 25000, "fun-budget": 7000})
		check(t, limits(t, f, time.March), map[string]int64{"groceries-budget": 40000, "dining-budget": 20000, "fun-budget": 10000})
	}
}

func TestMethodFlexAndClasses(t *testing.T) {
	f, api := household(t)
	steps := []func() (kernel.Receipt, error){
		func() (kernel.Receipt, error) { return api.SetMethod(t.Context(), budgets.Flex) },
		func() (kernel.Receipt, error) {
			return api.SetFlexAmount(t.Context(), budgets.FlexAmount{Amount: usd(120000), ForGood: true})
		},
		func() (kernel.Receipt, error) {
			return api.Classify(t.Context(), map[string]budgets.Class{"fun": budgets.Flexible, "travel": budgets.NonMonthly})
		},
	}
	for i, step := range steps {
		if receipt, err := step(); err != nil || !receipt.Changed() {
			t.Fatalf("step %d: %v", i, err)
		}
		if receipt, err := step(); err != nil || receipt.Changed() {
			t.Errorf("step %d changed something twice: %v", i, err)
		}
	}
	got, err := kernel.Query(t.Context(), f.Kernel, func(r kernel.Reader) (settings.Settings, error) { return kernel.Settings(r) })
	if err != nil || got.BudgetMethodology != "flex" || got.FlexBudget != 120000 {
		t.Errorf("got %+v, %v", got, err)
	}
	before := f.Store.Dump()
	_, method := api.SetMethod(t.Context(), "guess")
	_, negative := api.SetFlexAmount(t.Context(), budgets.FlexAmount{Amount: usd(-1), ForGood: true})
	_, euro := api.SetFlexAmount(t.Context(), budgets.FlexAmount{Amount: money.New(1, "EUR"), ForGood: true})
	_, class := api.Classify(t.Context(), map[string]budgets.Class{"dining": budgets.Fixed, "fun": "odd"})
	for want, err := range map[string]error{budgets.ProblemMethod: method, budgets.ProblemAmountOrZero: negative, budgets.ProblemCurrency: euro, budgets.ProblemClass: class} {
		if !reflect.DeepEqual(codes(err), []string{want}) {
			t.Errorf("got %v, want %s", err, want)
		}
	}
	if _, err := api.Classify(t.Context(), map[string]budgets.Class{"gone": budgets.Fixed}); !errors.Is(err, kernel.ErrNotFound) {
		t.Errorf("got %v, want ErrNotFound", err)
	}
	if !reflect.DeepEqual(before, f.Store.Dump()) {
		t.Error("a rejected change was saved")
	}
}

func savers(t *testing.T) (*kerneltest.Fixture, budgets.API) {
	f := kerneltest.New(t)
	kerneltest.Seed(t, f, kernel.Accounts,
		domain.Account{ID: "a", Name: "A", Currency: "USD", MonthlySavings: usd(1000)},
		domain.Account{ID: "b", Name: "B"},
		domain.Account{ID: "c", Name: "C", Currency: "EUR"},
		domain.Account{ID: "yen", Name: "Yen", Currency: "JPY"})
	if _, err := f.Do(t.Context(), kernel.Command{Name: "test.settings", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
		return kernel.PutSettings(tx, settings.Settings{BaseCurrency: "USD", FXRates: currency.Quotes(map[string]float64{"EUR": 2})})
	}}); err != nil {
		t.Fatal(err)
	}
	return f, budgets.New(f.Kernel)
}

func TestSpreadSavings(t *testing.T) {
	f, api := savers(t)
	monthly := func() map[string]money.Money {
		out := map[string]money.Money{}
		for _, a := range kerneltest.All(t, f, kernel.Accounts) {
			out[a.ID] = a.MonthlySavings
		}
		return out
	}
	spread := budgets.Spread{Amount: usd(10001), Accounts: []budgets.MonthlySavings{{"a", usd(1000)}, {"b", usd(0)}, {"c", money.New(0, "EUR")}, {"yen", money.New(0, "JPY")}}}
	receipt, err := api.SpreadSavings(t.Context(), spread)
	if err != nil || len(receipt.Notices) != 1 || receipt.Notices[0].Code != budgets.NoticeLeftOut {
		t.Fatalf("got %+v, %v", receipt.Notices, err)
	}
	// 100.01 over three accounts is 33.34, 33.34 and 33.33.
	if got := monthly(); got["a"] != usd(4334) || got["b"] != usd(3334) || got["c"].Amount != 1667 && got["c"].Amount != 1666 || got["yen"].Amount != 0 {
		t.Errorf("got %v", got)
	}
	if _, err := api.SpreadSavings(t.Context(), spread); !errors.Is(err, kernel.ErrConflict) {
		t.Errorf("a second submit: got %v, want ErrConflict", err)
	}
	for want, spread := range map[string]budgets.Spread{
		budgets.ProblemRate:         {Amount: usd(5), Accounts: spread.Accounts[3:]},
		budgets.ProblemNothingLeft:  {Amount: usd(5)},
		budgets.ProblemAmountOrZero: {Amount: usd(-5)},
	} {
		if _, err := api.SpreadSavings(t.Context(), spread); !reflect.DeepEqual(codes(err), []string{want}) {
			t.Errorf("got %v, want %s", err, want)
		}
	}
	if _, err := api.SpreadSavings(t.Context(), budgets.Spread{Amount: usd(5), Accounts: []budgets.MonthlySavings{{AccountID: "gone"}}}); !errors.Is(err, kernel.ErrNotFound) {
		t.Errorf("got %v, want ErrNotFound", err)
	}
}

func TestMonthlySavingsAndGoals(t *testing.T) {
	f, api := savers(t)
	for range 2 {
		if _, err := api.SetMonthlySavings(t.Context(), "b", usd(700)); err != nil {
			t.Fatal(err)
		}
	}
	if a := kerneltest.All(t, f, kernel.Accounts)[1]; a.MonthlySavings != usd(700) {
		t.Errorf("got %v", a.MonthlySavings)
	}
	if _, err := api.SetMonthlySavings(t.Context(), "c", usd(700)); !reflect.DeepEqual(codes(err), []string{budgets.ProblemCurrency}) {
		t.Errorf("got %v", err)
	}
	kerneltest.Seed(t, f, kernel.Goals,
		domain.Goal{ID: "trip", Name: "Trip", TargetAmount: usd(50000), CurrentAmount: usd(0)},
		domain.Goal{ID: "old", Name: "Old", TargetAmount: usd(50000), CurrentAmount: usd(0), Archived: true})
	if _, err := api.MatchGoal(t.Context(), "trip", usd(700)); err != nil {
		t.Fatal(err)
	}
	if receipt, err := api.MatchGoal(t.Context(), "trip", usd(700)); err != nil || receipt.Changed() {
		t.Errorf("matching twice changed something: %v", err)
	}
	if _, err := api.MatchGoal(t.Context(), "old", usd(700)); !reflect.DeepEqual(codes(err), []string{budgets.ProblemGoal}) {
		t.Errorf("got %v", err)
	}
	if _, err := api.MatchGoal(t.Context(), "trip", money.New(700, "EUR")); !reflect.DeepEqual(codes(err), []string{budgets.ProblemCurrency}) {
		t.Errorf("got %v", err)
	}
}
