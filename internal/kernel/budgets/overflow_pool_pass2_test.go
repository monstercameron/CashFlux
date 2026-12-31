// SPDX-License-Identifier: MIT

package budgets_test

import (
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/budgets"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/money"
)

// TestPoolCrossModeResetCoverAndResetRemoval checks pre/post checkpoint deficit diff
// across all pool currencies when moving between reset and category budgets or removing
// a reset budget whose surplus offset another reset deficit (P0 #1, P1 #9).
func TestPoolCrossModeResetCoverAndResetRemoval(t *testing.T) {
	f, api := seedPoolBase(t, date(time.February, 1))
	seedEURRate(t, f, 1)
	for _, d := range []budgets.Draft{
		{ID: "eur-pool", Name: "eur-pool", OwnerID: budgets.Shared, CategoryIDs: []string{"travel"}, Period: budgets.Monthly, Amount: money.New(10000, "EUR"), RolloverMode: budgets.RolloverPool},
		{ID: "eur-draw", Name: "eur-draw", OwnerID: budgets.Shared, CategoryIDs: []string{"fun"}, Period: budgets.Monthly, Amount: money.New(10000, "EUR"), RolloverMode: budgets.RolloverReset},
		poolDraft("usd-reset-src", "groceries", 10000, budgets.RolloverReset),
		poolDraft("usd-reset-over", "fuel", 10000, budgets.RolloverReset),
		poolDraft("usd-cat", "dining", 10000, budgets.RolloverCategory),
	} {
		if _, err := api.Add(t.Context(), d); err != nil {
			t.Fatal(err)
		}
	}
	// EUR pool +100, EUR draw 0, USD reset-src +100, USD reset-over -100, USD cat +100.
	// Household left=$200, stays=$100, fundedResidual=$100 -> EUR pooled=100 EUR.
	kerneltest.Seed(t, f, kernel.Transactions,
		domain.Transaction{ID: "eur-draw-spend", Date: date(time.February, 10), CategoryID: "fun", AccountID: "euros", Amount: money.New(-10000, "EUR")},
		spend("fuel-over", "fuel", date(time.February, 10), 20000),
	)
	f.Clock.Set(date(time.March, 15))
	if _, err := api.Cover(t.Context(), budgets.Cover{
		Day: date(time.March, 15), PoolStamps: poolStampsFor(t, api, date(time.March, 15)),
		Moves: []budgets.Move{{ToID: "eur-draw", Stamp: stamps(t, api)["eur-draw"], FromPool: money.New(10000, "EUR")}},
	}); err != nil {
		t.Fatalf("draw 100 EUR: %v", err)
	}
	// Backdated Feb cover moving $50 from USD reset-src into USD category drops EUR's funded pool to 50 EUR.
	if _, err := api.Cover(t.Context(), budgets.Cover{
		Day: date(time.February, 20),
		Moves: []budgets.Move{{
			ToID: "usd-cat", Stamp: stamps(t, api)["usd-cat"],
			From: map[string]money.Money{"usd-reset-src": usd(5000)},
		}},
	}); !slices.Contains(codes(err), budgets.ProblemPoolShort) {
		t.Fatalf("expected ProblemPoolShort for backdated reset->category cover starving EUR pool, got %v", err)
	}
	// Removing USD reset-src with history removes its +$80 offset, leaving EUR pool draw unfunded -> ProblemPoolUsed.
	if _, err := api.RemoveWithHistory(t.Context(), "usd-reset-src", stamps(t, api)["usd-reset-src"]); !slices.Contains(codes(err), budgets.ProblemPoolUsed) {
		t.Fatalf("expected ProblemPoolUsed removing reset surplus offset, got %v", err)
	}
}

// TestPoolMultiCurrencyCapAtHouseholdPooled verifies allocation caps at household
// Pooled rather than Pooled + Goes (P0 #2).
func TestPoolMultiCurrencyCapAtHouseholdPooled(t *testing.T) {
	f, api := seedPoolBase(t, date(time.February, 1))
	seedEURRate(t, f, 1)
	for _, d := range []budgets.Draft{
		poolDraft("usd-pool", "groceries", 10000, budgets.RolloverPool),
		{ID: "eur-pool", Name: "eur-pool", OwnerID: budgets.Shared, CategoryIDs: []string{"travel"}, Period: budgets.Monthly, Amount: money.New(10000, "EUR"), RolloverMode: budgets.RolloverPool},
		poolDraft("usd-reset", "fuel", 8000, budgets.RolloverReset),
	} {
		if _, err := api.Add(t.Context(), d); err != nil {
			t.Fatal(err)
		}
	}
	// USD pool +$100, EUR pool -$80, USD reset +$80 -> Left=$100, Pooled=$20, Goes=$80.
	kerneltest.Seed(t, f, kernel.Transactions,
		domain.Transaction{ID: "eur-over", Date: date(time.February, 10), CategoryID: "travel", AccountID: "euros", Amount: money.New(-18000, "EUR")},
	)
	f.Clock.Set(date(time.March, 15))
	cl, err := api.Closing(t.Context(), date(time.February, 1), "")
	if err != nil {
		t.Fatal(err)
	}
	if cl.Pooled.Amount != usd(2000) || cl.Goes.Amount != usd(8000) {
		t.Fatalf("expected Pooled=$20 Goes=$80, got Pooled=%v Goes=%v", cl.Pooled.Amount, cl.Goes.Amount)
	}
	page, err := api.Page(t.Context(), budgets.View{From: date(time.March, 1), To: date(time.March, 31)})
	if err != nil {
		t.Fatal(err)
	}
	if pc := poolCurrency(t, page.OverflowPool, "USD"); pc.Contributed != usd(2000) || pc.Available != usd(2000) {
		t.Fatalf("expected USD pool credit capped at $20, got %+v", pc)
	}
}

// TestPoolSpendingSwitchedToSavingSettlesEarlierMonth verifies monthCheckpoints resolves
// direction historically instead of skipping currently-saving budgets (P0 #3 part 2).
func TestPoolSpendingSwitchedToSavingSettlesEarlierMonth(t *testing.T) {
	f, api := seedPoolBase(t, date(time.February, 1))
	if _, err := api.Add(t.Context(), poolDraft("b1", "groceries", 10000, budgets.RolloverPool)); err != nil {
		t.Fatal(err)
	}
	f.Clock.Set(date(time.March, 5))
	fm := form(t, api, "b1", date(time.March, 5))
	fm.Saving = true
	fm.RolloverMode = budgets.RolloverReset
	if _, err := api.Edit(t.Context(), budgets.Edit{Draft: fm.Draft, Stamp: fm.Stamp}); err != nil {
		t.Fatal(err)
	}
	page, err := api.Page(t.Context(), budgets.View{From: date(time.March, 1), To: date(time.March, 31)})
	if err != nil {
		t.Fatal(err)
	}
	if pc := poolCurrency(t, page.OverflowPool, "USD"); pc.Contributed != usd(10000) || pc.Available != usd(10000) {
		t.Fatalf("expected Feb spending pool budget switched to saving in Mar to settle $100, got %+v", pc)
	}
}

// TestPoolHistoricalUnratedBillVersionBlocksDraw checks unratedBillMissing iterates
// bill.Versions() and checks account ownership (P1 #5).
func TestPoolHistoricalUnratedBillVersionBlocksDraw(t *testing.T) {
	f, api := seedPoolBase(t, date(time.February, 1))
	for _, d := range []budgets.Draft{
		poolDraft("pool-g", "groceries", 10000, budgets.RolloverPool),
		poolDraft("dining", "dining", 10000, budgets.RolloverReset),
	} {
		if _, err := api.Add(t.Context(), d); err != nil {
			t.Fatal(err)
		}
	}
	kerneltest.Seed(t, f, kernel.Recurring, domain.Recurring{
		ID: "hist-eur", Label: "Annual Fee", Amount: usd(-12000),
		Cadence: domain.CadenceYearly, NextDue: date(time.December, 1), FirstDue: date(time.January, 1),
		CategoryID: "groceries", AccountID: "checking", SmoothIntoBudgets: true, CreatedAt: date(time.January, 1),
		History: domain.BillVersions{{
			Until: date(time.February, 15), Amount: money.New(-12000, "EUR"),
			Cadence: domain.CadenceYearly, CategoryID: "groceries", AccountID: "euros",
			Spread: true, First: date(time.January, 1), Through: date(time.December, 1),
		}},
	})
	f.Clock.Set(date(time.March, 15))
	page, err := api.Page(t.Context(), budgets.View{From: date(time.March, 1), To: date(time.March, 31)})
	if err != nil {
		t.Fatal(err)
	}
	if pc := poolCurrency(t, page.OverflowPool, "USD"); !slices.Contains(pc.Missing, "EUR") || pc.Available != usd(0) {
		t.Fatalf("expected historical EUR bill version flagged missing, got %+v", pc)
	}
	if _, err := api.Cover(t.Context(), budgets.Cover{
		Day: date(time.March, 15), PoolStamps: poolStampsFor(t, api, date(time.March, 15)),
		Moves: []budgets.Move{{ToID: "dining", Stamp: stamps(t, api)["dining"], FromPool: usd(1000)}},
	}); !slices.Contains(codes(err), budgets.ProblemPoolIncomplete) {
		t.Fatalf("expected ProblemPoolIncomplete for historical EUR bill version, got %v", err)
	}
}

// TestPoolRenameHistoricalSavingResetBeforeSwitchToSpendingPool validates historical
// effective rollover mode when rollover is untouched on Edit (P1 #6).
func TestPoolRenameHistoricalSavingResetBeforeSwitchToSpendingPool(t *testing.T) {
	f, api := seedPoolBase(t, date(time.February, 1))
	d := poolDraft("b1", "salary", 10000, budgets.RolloverReset)
	d.Saving = true
	if _, err := api.Add(t.Context(), d); err != nil {
		t.Fatal(err)
	}
	f.Clock.Set(date(time.March, 5))
	fm := form(t, api, "b1", date(time.March, 5))
	fm.Saving = false
	fm.RolloverMode = budgets.RolloverPool
	if _, err := api.Edit(t.Context(), budgets.Edit{Draft: fm.Draft, Stamp: fm.Stamp}); err != nil {
		t.Fatal(err)
	}
	febForm := form(t, api, "b1", date(time.February, 15))
	if !febForm.Saving || febForm.RolloverMode != budgets.RolloverReset {
		t.Fatalf("expected Feb saving/reset, got saving=%v mode=%s", febForm.Saving, febForm.RolloverMode)
	}
	febForm.Name = "Renamed Feb"
	if _, err := api.Edit(t.Context(), budgets.Edit{Draft: febForm.Draft, Stamp: febForm.Stamp}); err != nil {
		t.Fatalf("expected renaming Feb saving/reset to succeed: %v", err)
	}
	gotFeb := form(t, api, "b1", date(time.February, 15))
	gotMar := form(t, api, "b1", date(time.March, 15))
	if !gotFeb.Saving || gotFeb.RolloverMode != budgets.RolloverReset {
		t.Fatalf("expected Feb still saving/reset, got %+v", gotFeb.Draft)
	}
	if gotMar.Saving || gotMar.RolloverMode != budgets.RolloverPool {
		t.Fatalf("expected Mar still spending/pool, got %+v", gotMar.Draft)
	}
}

// TestPoolFlexExcludesSuspendedWeekInSameMonth verifies post-Flex checkpoints never
// resurrect a period that ended during Flex suspension (P1 #10).
func TestPoolFlexExcludesSuspendedWeekInSameMonth(t *testing.T) {
	f, api := seedPoolBase(t, date(time.March, 1))
	wk := poolDraft("wk-pool", "groceries", 10000, budgets.RolloverPool)
	wk.Period = budgets.Weekly
	if _, err := api.Add(t.Context(), wk); err != nil {
		t.Fatal(err)
	}
	// Week ending Mar 8 (+$100) settles before Flex. Enable Flex Mar 10..Mar 18 to cover Mar 15 week (+$100).
	f.Clock.Set(date(time.March, 10))
	if _, err := api.SetMethod(t.Context(), budgets.Flex); err != nil {
		t.Fatal(err)
	}
	f.Clock.Set(date(time.March, 18))
	if _, err := api.SetMethod(t.Context(), budgets.Simple); err != nil {
		t.Fatal(err)
	}
	// Mar 22 checkpoint settles Week 3 (+$100) while keeping Week 2 (Mar 15) excluded -> exactly $200.
	f.Clock.Set(date(time.March, 23))
	page, err := api.Page(t.Context(), budgets.View{From: date(time.March, 1), To: date(time.March, 31)})
	if err != nil {
		t.Fatal(err)
	}
	if pc := poolCurrency(t, page.OverflowPool, "USD"); pc.Contributed != usd(20000) || pc.Available != usd(20000) {
		t.Fatalf("expected $200 total excluding Flex week Mar 15, got %+v", pc)
	}
}

// TestPoolStampInvalidatedByOffsettingContributionEdits verifies poolStamp hashes ordered
// contribution events so offsetting edits still reject stale offers (P1 #12).
func TestPoolStampInvalidatedByOffsettingContributionEdits(t *testing.T) {
	f, api := seedPoolBase(t, date(time.February, 1))
	for _, d := range []budgets.Draft{
		poolDraft("contrib", "groceries", 10000, budgets.RolloverPool),
		poolDraft("dining", "dining", 10000, budgets.RolloverReset),
	} {
		if _, err := api.Add(t.Context(), d); err != nil {
			t.Fatal(err)
		}
	}
	f.Clock.Set(date(time.April, 5))
	offerBefore, err := api.CoverOffer(t.Context(), budgets.CoverAsk{
		Day: date(time.April, 5), PoolOnly: true, To: map[string]money.Money{"dining": usd(5000)},
	})
	if err != nil {
		t.Fatal(err)
	}
	// Offset Feb -$20 and Mar +$20 (by reducing Mar spend after starting with $20 spend).
	kerneltest.Seed(t, f, kernel.Transactions,
		spend("feb-20", "groceries", date(time.February, 10), 2000),
		domain.Transaction{ID: "mar-refund", Date: date(time.March, 10), CategoryID: "groceries", AccountID: "checking", Amount: usd(2000)},
	)
	offerAfter, err := api.CoverOffer(t.Context(), budgets.CoverAsk{
		Day: date(time.April, 5), PoolOnly: true, To: map[string]money.Money{"dining": usd(5000)},
	})
	if err != nil {
		t.Fatal(err)
	}
	if offerBefore.PoolStamps["USD"] == offerAfter.PoolStamps["USD"] {
		t.Fatalf("expected PoolStamps[USD] to change on offsetting contribution edit")
	}
	if _, err := api.Cover(t.Context(), budgets.Cover{
		Day: date(time.April, 5), PoolStamps: offerBefore.PoolStamps,
		Moves: []budgets.Move{{ToID: "dining", Stamp: stamps(t, api)["dining"], FromPool: usd(5000)}},
	}); !errors.Is(err, kernel.ErrConflict) {
		t.Fatalf("expected ErrConflict for stale offer after offsetting contribution edit, got %v", err)
	}
}

// TestWholeCushionBaseProratesYearlyPoolDraw checks Whole.CushionBase uses the same
// period proration loop as wholeLimit (P1 #17).
func TestWholeCushionBaseProratesYearlyPoolDraw(t *testing.T) {
	f, api := seedPoolBase(t, date(time.February, 1))
	yr := poolDraft("yr-dining", "dining", 120000, budgets.RolloverReset)
	yr.Period = budgets.Yearly
	for _, d := range []budgets.Draft{
		poolDraft("contrib", "groceries", 20000, budgets.RolloverPool),
		yr,
	} {
		if _, err := api.Add(t.Context(), d); err != nil {
			t.Fatal(err)
		}
	}
	f.Clock.Set(date(time.April, 15))
	if _, err := api.Cover(t.Context(), budgets.Cover{
		Day: date(time.April, 15), PoolStamps: poolStampsFor(t, api, date(time.April, 15)),
		Moves: []budgets.Move{{ToID: "yr-dining", Stamp: stamps(t, api)["yr-dining"], FromPool: usd(12000)}},
	}); err != nil {
		t.Fatal(err)
	}
	page, err := api.Page(t.Context(), budgets.View{From: date(time.April, 1), To: date(time.April, 30)})
	if err != nil {
		t.Fatal(err)
	}
	// contrib $200/mo + yr-dining $100/mo + prorated $10 pool draw = $310 Whole.Limit, $300 Whole.CushionBase.
	if page.Whole == nil {
		t.Fatalf("expected Whole summary")
	}
	if diff := page.Whole.Limit.Amount.Amount - page.Whole.CushionBase.Amount; diff != 1000 {
		t.Fatalf("expected prorated $10 cushion (Limit=%v CushionBase=%v), got diff=%d",
			page.Whole.Limit.Amount, page.Whole.CushionBase, diff)
	}
}

// TestPoolCanCoverOverExcludesEndedBudgets checks CanCoverOver ignores ended budgets
// in historical months (P2 #18).
func TestPoolCanCoverOverExcludesEndedBudgets(t *testing.T) {
	f, api := seedPoolBase(t, date(time.February, 1))
	for _, d := range []budgets.Draft{
		poolDraft("contrib", "groceries", 10000, budgets.RolloverPool),
		poolDraft("dining", "dining", 10000, budgets.RolloverReset),
	} {
		if _, err := api.Add(t.Context(), d); err != nil {
			t.Fatal(err)
		}
	}
	kerneltest.Seed(t, f, kernel.Transactions, spend("feb-over", "dining", date(time.February, 10), 15000))
	f.Clock.Set(date(time.March, 15))
	if _, err := api.Remove(t.Context(), "dining", stamps(t, api)["dining"]); err != nil {
		t.Fatal(err)
	}
	page, err := api.Page(t.Context(), budgets.View{From: date(time.February, 1), To: date(time.February, 28)})
	if err != nil {
		t.Fatal(err)
	}
	if pc := poolCurrency(t, page.OverflowPool, "USD"); pc.CanCoverOver {
		t.Fatalf("expected CanCoverOver false when only ended overspent budget exists")
	}
}

// TestPoolExpiredUnratedBillVersionDoesNotBlockLaterSettlement verifies an expired EUR bill
// version replaced by USD does not block later USD-only pool settlement (P1 #5).
func TestPoolExpiredUnratedBillVersionDoesNotBlockLaterSettlement(t *testing.T) {
	f, api := seedPoolBase(t, date(time.February, 1))
	if _, err := api.Add(t.Context(), poolDraft("contrib", "groceries", 10000, budgets.RolloverPool)); err != nil {
		t.Fatal(err)
	}
	kerneltest.Seed(t, f, kernel.Recurring, domain.Recurring{
		ID: "r-old-eur", Label: "Annual", Amount: usd(-12000), Cadence: domain.CadenceYearly,
		NextDue: date(time.December, 1), FirstDue: date(time.February, 1),
		CategoryID: "groceries", AccountID: "checking", SmoothIntoBudgets: true,
		CreatedAt: date(time.January, 1),
		History: []domain.BillVersion{{
			Until: date(time.January, 31), Through: date(time.January, 31),
			Amount: money.New(-12000, "EUR"), Cadence: domain.CadenceYearly,
			CategoryID: "groceries", AccountID: "euros", Spread: true,
		}},
	})
	f.Clock.Set(date(time.March, 15))
	page, err := api.Page(t.Context(), budgets.View{From: date(time.March, 1), To: date(time.March, 31)})
	if err != nil {
		t.Fatal(err)
	}
	if pc := poolCurrency(t, page.OverflowPool, "USD"); len(pc.Missing) > 0 || !pc.Available.IsPositive() {
		t.Fatalf("expected expired January EUR bill version not to block February USD settlement, got %+v", pc)
	}
}

// TestPoolNonSpreadBillDueOnUntilBoundaryDoesNotBlockPriorMonth verifies a non-spread EUR
// bill due exactly on March 1 (the exclusive `until` boundary of February) does not block
// February's USD pool settlement (P1 #5 boundary).
func TestPoolNonSpreadBillDueOnUntilBoundaryDoesNotBlockPriorMonth(t *testing.T) {
	f, api := seedPoolBase(t, date(time.February, 1))
	if _, err := api.Add(t.Context(), poolDraft("contrib", "groceries", 10000, budgets.RolloverPool)); err != nil {
		t.Fatal(err)
	}
	// Non-spread yearly EUR bill first due on March 1 (exact `until` boundary of February).
	kerneltest.Seed(t, f, kernel.Recurring, domain.Recurring{
		ID: "r-mar1-eur", Label: "March 1 EUR Bill", Amount: money.New(-5000, "EUR"),
		Cadence: domain.CadenceYearly, NextDue: date(time.March, 1), FirstDue: date(time.March, 1),
		CategoryID: "groceries", AccountID: "euros", CreatedAt: date(time.January, 1),
	})
	f.Clock.Set(date(time.March, 15))
	page, err := api.Page(t.Context(), budgets.View{From: date(time.March, 1), To: date(time.March, 31)})
	if err != nil {
		t.Fatal(err)
	}
	if pc := poolCurrency(t, page.OverflowPool, "USD"); len(pc.Missing) > 0 || pc.Available != usd(10000) {
		t.Fatalf("expected March 1 EUR bill not to block February USD settlement, got %+v", pc)
	}
}

// TestPoolFlexUnratedSuspendedWeekDoesNotDropLaterValidWeek verifies an unrated foreign spend
// during a Flex-suspended week does not drop subsequent post-Flex weeks (P1 #10).
func TestPoolFlexUnratedSuspendedWeekDoesNotDropLaterValidWeek(t *testing.T) {
	f, api := seedPoolBase(t, date(time.March, 1))
	if _, err := api.Add(t.Context(), budgets.Draft{
		ID: "wk-pool", Name: "wk-pool", OwnerID: budgets.Shared, CategoryIDs: []string{"groceries"},
		Period: budgets.Weekly, Amount: usd(10000), RolloverMode: budgets.RolloverPool, Day: date(time.March, 1),
	}); err != nil {
		t.Fatal(err)
	}
	// Week 1 (Mar 1-7) ends Mar 8 cleanly. Switch to Flex on Mar 10.
	f.Clock.Set(date(time.March, 10))
	if _, err := api.SetMethod(t.Context(), budgets.Flex); err != nil {
		t.Fatal(err)
	}
	// Unrated EUR spend in suspended Week 2 (Mar 8-14, ends Mar 15 during Flex).
	kerneltest.Seed(t, f, kernel.Transactions, domain.Transaction{
		ID: "unrated-wk2", Date: date(time.March, 12), CategoryID: "groceries", AccountID: "euros", Amount: money.New(-1000, "EUR"),
	})
	// Leave Flex on Mar 16 so Week 3 (Mar 15-21, ends Mar 22) settles cleanly.
	f.Clock.Set(date(time.March, 16))
	if _, err := api.SetMethod(t.Context(), budgets.Simple); err != nil {
		t.Fatal(err)
	}
	f.Clock.Set(date(time.March, 25))
	page, err := api.Page(t.Context(), budgets.View{From: date(time.March, 1), To: date(time.March, 31)})
	if err != nil {
		t.Fatal(err)
	}
	if pc := poolCurrency(t, page.OverflowPool, "USD"); pc.Contributed != usd(20000) || len(pc.Missing) > 0 {
		t.Fatalf("expected Week 1 + Week 3 ($200) settled cleanly ignoring unrated Flex Week 2, got %+v", pc)
	}
}

// TestWholeCushionBaseProratesCarryAndPoolSeparately checks separate rounding matches wholeLimit (P1 #17).
func TestWholeCushionBaseProratesCarryAndPoolSeparately(t *testing.T) {
	f, api := seedPoolBase(t, time.Date(2025, time.January, 1, 0, 0, 0, 0, time.UTC))
	// Yearly budget starting Jan 1, 2025 ($120.00/yr) leaves 6 cents in 2025 (carried into 2026)
	// and gets a 6-cent pool draw in 2026: RaiseInWindow prorates monthly by 1/12, so separate
	// proration gives round(6/12)=1c + round(6/12)=1c = 2c (Limit=1002c, CushionBase=1000c),
	// matching periodExtra (whereas combined 12c would prorate to 1c -> CushionBase=1001c).
	kerneltest.Seed(t, f, kernel.Budgets,
		domain.Budget{
			ID: "yr-both", Name: "yr-both", OwnerID: budgets.Shared, Scope: domain.ScopeShared,
			CategoryID: "dining", Period: domain.PeriodYearly, Limit: usd(12000),
			EffectiveFrom: time.Date(2025, time.January, 1, 0, 0, 0, 0, time.UTC),
			Rollover:      true, RolloverMode: domain.RolloverCategory,
			RolloverStart:    time.Date(2025, time.January, 1, 0, 0, 0, 0, time.UTC),
			PeriodBoosts:     map[string]int64{"2026-01-01": 6},
			PeriodPoolCovers: map[string]int64{"2026-01-01": 6},
		},
	)
	kerneltest.Seed(t, f, kernel.Transactions,
		domain.Transaction{ID: "spend-2025", Date: time.Date(2025, time.June, 1, 0, 0, 0, 0, time.UTC), CategoryID: "dining", AccountID: "checking", Amount: usd(-11994)},
	)
	f.Clock.Set(date(time.April, 15))
	page, err := api.Page(t.Context(), budgets.View{From: date(time.April, 1), To: date(time.April, 30)})
	if err != nil {
		t.Fatal(err)
	}
	if page.Whole == nil {
		t.Fatalf("expected Whole summary")
	}
	if page.Whole.Limit.Amount != usd(1002) || page.Whole.CushionBase != usd(1000) {
		t.Fatalf("expected Limit=1002c and CushionBase=1000c (2c cushion matching separate periodExtra rounding), got Limit=%v CushionBase=%v",
			page.Whole.Limit.Amount, page.Whole.CushionBase)
	}
}
