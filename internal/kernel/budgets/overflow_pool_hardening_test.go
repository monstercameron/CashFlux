// SPDX-License-Identifier: MIT

package budgets_test

import (
	"encoding/json"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/budgets"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/money"
)

func seedEURRate(t *testing.T, f *kerneltest.Fixture, rate float64) {
	t.Helper()
	if _, err := f.Kernel.Do(t.Context(), kernel.Command{
		Name: "test.fx", Needs: kernel.EditRecords,
		Plan: func(tx *kernel.Tx) error {
			st, err := kernel.Settings(tx)
			if err != nil {
				return err
			}
			st.FXRates = currency.Quotes(map[string]float64{"EUR": rate})
			return kernel.PutSettings(tx, st)
		},
	}); err != nil {
		t.Fatal(err)
	}
}

func readLedger(t *testing.T, f *kerneltest.Fixture, cur string) domain.OverflowPoolLedger {
	t.Helper()
	ledger, err := kernel.Query(t.Context(), f.Kernel, func(r kernel.Reader) (domain.OverflowPoolLedger, error) {
		var out domain.OverflowPoolLedger
		raw, _, err := kernel.Value(r, kernel.Values, "cashflux:budgets:overflow-pool:"+cur)
		if err != nil || raw == "" {
			return out, err
		}
		err = json.Unmarshal([]byte(raw), &out)
		return out, err
	})
	if err != nil {
		t.Fatal(err)
	}
	return ledger
}

// TestPoolPostMutationChronologicalCheck (P0 #1)
func TestPoolPostMutationChronologicalCheck(t *testing.T) {
	f, api := seedPoolBase(t, date(time.February, 1))
	for _, d := range []budgets.Draft{
		poolDraft("contrib", "groceries", 10000, budgets.RolloverPool),
		poolDraft("dining", "dining", 10000, budgets.RolloverReset),
	} {
		if _, err := api.Add(t.Context(), d); err != nil {
			t.Fatal(err)
		}
	}
	// Feb contributes $100, Mar contributes $100, Apr draws $100.
	f.Clock.Set(date(time.April, 5))
	if _, err := api.Cover(t.Context(), budgets.Cover{
		Day: date(time.April, 5), PoolStamps: poolStampsFor(t, api, date(time.April, 5)),
		Moves: []budgets.Move{{ToID: "dining", Stamp: stamps(t, api)["dining"], FromPool: usd(10000)}},
	}); err != nil {
		t.Fatal(err)
	}
	// Backdated Mar cover drawing $100 from pool + taking $50 from Mar's pool-mode contributor
	// into reset budget must be refused with ProblemPoolShort and leave store unchanged.
	st := stamps(t, api)
	ps := poolStampsFor(t, api, date(time.March, 15))
	if _, err := api.Cover(t.Context(), budgets.Cover{
		Day: date(time.March, 15), PoolStamps: ps,
		Moves: []budgets.Move{{
			ToID: "dining", Stamp: st["dining"],
			FromPool: usd(10000),
			From:     map[string]money.Money{"contrib": usd(5000)},
		}},
	}); !slices.Contains(codes(err), budgets.ProblemPoolShort) {
		t.Fatalf("expected ProblemPoolShort for backdated cover breaking April checkpoint, got %v", err)
	}
	if got := readLedger(t, f, "USD"); len(got.Draws) != 1 || got.Draws[0].AmountMinor != 10000 {
		t.Fatalf("expected rollback leaving only April draw, got %+v", got)
	}
	if got := stamps(t, api)["dining"]; got != st["dining"] {
		t.Fatalf("expected dining budget unchanged after rollback")
	}
}

// TestPoolMultiCurrencyOverspendNetting (P0 #2)
func TestPoolMultiCurrencyOverspendNetting(t *testing.T) {
	f, api := seedPoolBase(t, date(time.February, 1))
	seedEURRate(t, f, 1)
	if _, err := api.Add(t.Context(), poolDraft("usd-pool", "groceries", 10000, budgets.RolloverPool)); err != nil {
		t.Fatal(err)
	}
	euReset := budgets.Draft{
		ID: "eur-reset", Name: "eur-reset", OwnerID: budgets.Shared, CategoryIDs: []string{"travel"},
		Period: budgets.Monthly, Amount: money.New(10000, "EUR"), RolloverMode: budgets.RolloverReset,
	}
	if _, err := api.Add(t.Context(), euReset); err != nil {
		t.Fatal(err)
	}
	// USD pool leaves $100; EUR reset overspends 80 EUR (= $80 USD at 1:1).
	kerneltest.Seed(t, f, kernel.Transactions,
		domain.Transaction{ID: "eur-over", Date: date(time.February, 10), CategoryID: "travel", AccountID: "euros", Amount: money.New(-18000, "EUR")},
	)
	f.Clock.Set(date(time.March, 15))
	cl, err := api.Closing(t.Context(), date(time.February, 1), "")
	if err != nil {
		t.Fatal(err)
	}
	if cl.Pooled.Amount != usd(2000) {
		t.Fatalf("expected Closing.Pooled $20, got %+v", cl)
	}
	page, err := api.Page(t.Context(), budgets.View{From: date(time.March, 1), To: date(time.March, 31)})
	if err != nil {
		t.Fatal(err)
	}
	pc := poolCurrency(t, page.OverflowPool, "USD")
	if pc.Contributed != usd(2000) || pc.Available != usd(2000) {
		t.Fatalf("expected USD pool $20 after EUR overspend netting, got %+v", pc)
	}
}

// TestPoolWeeklyIncrementalSettlementCheckpoints (P0 #3)
func TestPoolWeeklyIncrementalSettlementCheckpoints(t *testing.T) {
	f, api := seedPoolBase(t, date(time.March, 1))
	wk := poolDraft("wk-pool", "groceries", 10000, budgets.RolloverPool)
	wk.Period = budgets.Weekly
	if _, err := api.Add(t.Context(), wk); err != nil {
		t.Fatal(err)
	}
	if _, err := api.Add(t.Context(), poolDraft("dining", "dining", 10000, budgets.RolloverReset)); err != nil {
		t.Fatal(err)
	}
	// Week 1 (Mar 1..Mar 8) spends $0 -> settles $100 on Mar 8.
	// Draw $100 on Mar 9.
	f.Clock.Set(date(time.March, 9))
	if _, err := api.Cover(t.Context(), budgets.Cover{
		Day: date(time.March, 9), PoolStamps: poolStampsFor(t, api, date(time.March, 9)),
		Moves: []budgets.Move{{ToID: "dining", Stamp: stamps(t, api)["dining"], FromPool: usd(10000)}},
	}); err != nil {
		t.Fatalf("draw on Mar 9 after Week 1 settled: %v", err)
	}
	// Week 2 (Mar 8..Mar 15) spends $50 -> settles +$50 on Mar 15.
	kerneltest.Seed(t, f, kernel.Transactions, spend("wk2", "groceries", date(time.March, 10), 5000))
	f.Clock.Set(date(time.March, 15))
	page, err := api.Page(t.Context(), budgets.View{From: date(time.March, 1), To: date(time.March, 31)})
	if err != nil {
		t.Fatal(err)
	}
	pc := poolCurrency(t, page.OverflowPool, "USD")
	if pc.Contributed != usd(15000) || pc.Drawn != usd(10000) || pc.Available != usd(5000) || pc.Shortfall != usd(0) {
		t.Fatalf("expected $150 contributed / $100 drawn / $50 available / $0 shortfall, got %+v", pc)
	}
}

// TestClosingUncoveredConservation (P1 #4)
func TestClosingUncoveredConservation(t *testing.T) {
	f, api := seedPoolBase(t, date(time.February, 1))
	for _, d := range []budgets.Draft{
		poolDraft("cat-b", "travel", 10000, budgets.RolloverCategory),
		poolDraft("reset-b", "fuel", 10000, budgets.RolloverReset),
	} {
		if _, err := api.Add(t.Context(), d); err != nil {
			t.Fatal(err)
		}
	}
	kerneltest.Seed(t, f, kernel.Transactions,
		spend("t1", "travel", date(time.February, 5), 200),
		spend("t2", "fuel", date(time.February, 5), 12400),
	)
	f.Clock.Set(date(time.March, 15))
	cl, err := api.Closing(t.Context(), date(time.February, 1), "")
	if err != nil {
		t.Fatal(err)
	}
	if cl.Stays.Amount != usd(9800) || cl.Left.Amount != usd(7400) || cl.Uncovered.Amount != usd(2400) ||
		!cl.Pooled.Amount.IsZero() || !cl.Goes.Amount.IsZero() || !cl.Added.Amount.IsZero() {
		t.Fatalf("unexpected closing: %+v", cl)
	}
	lhs := cl.Stays.Amount.Amount + cl.Pooled.Amount.Amount + cl.Goes.Amount.Amount + cl.Added.Amount.Amount - cl.Uncovered.Amount.Amount
	if lhs != cl.Left.Amount.Amount {
		t.Fatalf("conservation failed: %d != %d", lhs, cl.Left.Amount.Amount)
	}
}

// TestPoolUnratedSmoothedBillBlocksDraw (P1 #5)
func TestPoolUnratedSmoothedBillBlocksDraw(t *testing.T) {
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
		ID: "eur-annual", Label: "Annual EUR Fee", Amount: money.New(-12000, "EUR"),
		Cadence: domain.CadenceYearly, NextDue: date(time.December, 1), FirstDue: date(time.January, 1),
		CategoryID: "groceries", AccountID: "euros", SmoothIntoBudgets: true, CreatedAt: date(time.January, 1),
	})
	f.Clock.Set(date(time.March, 15))
	page, err := api.Page(t.Context(), budgets.View{From: date(time.March, 1), To: date(time.March, 31)})
	if err != nil {
		t.Fatal(err)
	}
	if pc := poolCurrency(t, page.OverflowPool, "USD"); !slices.Contains(pc.Missing, "EUR") || pc.Available != usd(0) {
		t.Fatalf("expected EUR missing and $0 available, got %+v", pc)
	}
	if _, err := api.Cover(t.Context(), budgets.Cover{
		Day: date(time.March, 15), PoolStamps: poolStampsFor(t, api, date(time.March, 15)),
		Moves: []budgets.Move{{ToID: "dining", Stamp: stamps(t, api)["dining"], FromPool: usd(1000)}},
	}); !slices.Contains(codes(err), budgets.ProblemPoolIncomplete) {
		t.Fatalf("expected ProblemPoolIncomplete, got %v", err)
	}
}

// TestPoolHistoricalEditPreservesRolloverHistory (P1 #6)
func TestPoolHistoricalEditPreservesRolloverHistory(t *testing.T) {
	f, api := seedPoolBase(t, date(time.February, 1))
	if _, err := api.Add(t.Context(), poolDraft("b1", "groceries", 10000, budgets.RolloverPool)); err != nil {
		t.Fatal(err)
	}
	f.Clock.Set(date(time.March, 5))
	fm := form(t, api, "b1", date(time.March, 5))
	fm.RolloverMode = budgets.RolloverReset
	if _, err := api.Edit(t.Context(), budgets.Edit{Draft: fm.Draft, Stamp: fm.Stamp}); err != nil {
		t.Fatal(err)
	}
	// Editing Feb's name on Feb 15 keeps Feb as Pool and Mar as Reset.
	febForm := form(t, api, "b1", date(time.February, 15))
	if febForm.RolloverMode != budgets.RolloverPool {
		t.Fatalf("expected Feb Form RolloverMode Pool, got %s", febForm.RolloverMode)
	}
	febForm.Name = "Groceries Renamed"
	if _, err := api.Edit(t.Context(), budgets.Edit{Draft: febForm.Draft, Stamp: febForm.Stamp}); err != nil {
		t.Fatal(err)
	}
	if got := form(t, api, "b1", date(time.February, 15)).RolloverMode; got != budgets.RolloverPool {
		t.Fatalf("expected Feb still Pool, got %s", got)
	}
	if got := form(t, api, "b1", date(time.March, 15)).RolloverMode; got != budgets.RolloverReset {
		t.Fatalf("expected Mar still Reset, got %s", got)
	}
	page, err := api.Page(t.Context(), budgets.View{From: date(time.March, 1), To: date(time.March, 31)})
	if err != nil {
		t.Fatal(err)
	}
	if pc := poolCurrency(t, page.OverflowPool, "USD"); pc.Contributed != usd(10000) {
		t.Fatalf("expected Feb's $100 pool contribution preserved, got %+v", pc)
	}
}

// TestPoolCadenceChangeRekeysLedgerDraws (P1 #7)
func TestPoolCadenceChangeRekeysLedgerDraws(t *testing.T) {
	f, api := seedPoolBase(t, date(time.February, 1))
	for _, d := range []budgets.Draft{
		poolDraft("contrib", "groceries", 10000, budgets.RolloverPool),
		poolDraft("dining", "dining", 10000, budgets.RolloverReset),
	} {
		if _, err := api.Add(t.Context(), d); err != nil {
			t.Fatal(err)
		}
	}
	f.Clock.Set(date(time.March, 15))
	if _, err := api.Cover(t.Context(), budgets.Cover{
		Day: date(time.March, 15), PoolStamps: poolStampsFor(t, api, date(time.March, 15)),
		Moves: []budgets.Move{{ToID: "dining", Stamp: stamps(t, api)["dining"], FromPool: usd(4000)}},
	}); err != nil {
		t.Fatal(err)
	}
	fm := form(t, api, "dining", date(time.March, 15))
	fm.Period = budgets.Weekly
	if _, err := api.Edit(t.Context(), budgets.Edit{Draft: fm.Draft, Stamp: fm.Stamp}); err != nil {
		t.Fatal(err)
	}
	ledger := readLedger(t, f, "USD")
	if len(ledger.Draws) != 1 || ledger.Draws[0].PeriodStart == "2026-03-01" {
		t.Fatalf("expected draw PeriodStart rekeyed from monthly 2026-03-01, got %+v", ledger.Draws)
	}
	dining, err := kernel.Query(t.Context(), f.Kernel, func(r kernel.Reader) (domain.Budget, error) {
		return kernel.Require(r, kernel.Budgets, "dining")
	})
	if err != nil {
		t.Fatal(err)
	}
	ps := ledger.Draws[0].PeriodStart
	if dining.PeriodPoolCovers[ps] != 4000 || dining.PeriodBoosts[ps] != 4000 {
		t.Fatalf("expected budget maps and ledger PeriodStart %s aligned, got boosts=%v pool=%v", ps, dining.PeriodBoosts, dining.PeriodPoolCovers)
	}
}

// TestPoolOnceUnionWithRelease (P1 #8)
func TestPoolOnceUnionWithRelease(t *testing.T) {
	f, api := seedPoolBase(t, date(time.February, 1))
	for _, d := range []budgets.Draft{
		poolDraft("contrib", "groceries", 10000, budgets.RolloverPool),
		poolDraft("dining", "dining", 10000, budgets.RolloverReset),
	} {
		if _, err := api.Add(t.Context(), d); err != nil {
			t.Fatal(err)
		}
	}
	f.Clock.Set(date(time.March, 15))
	if _, err := api.Cover(t.Context(), budgets.Cover{
		Day: date(time.March, 15), PoolStamps: poolStampsFor(t, api, date(time.March, 15)),
		Moves: []budgets.Move{{ToID: "dining", Stamp: stamps(t, api)["dining"], FromPool: usd(5000)}},
	}); err != nil {
		t.Fatal(err)
	}
	// Spend $100 so Release lowers Dining by $50 (deleting PeriodBoosts["2026-03-01"]).
	kerneltest.Seed(t, f, kernel.Transactions, spend("d1", "dining", date(time.March, 10), 10000))
	if _, err := api.Release(t.Context(), "dining", stamps(t, api)["dining"], date(time.March, 15)); err != nil {
		t.Fatal(err)
	}
	page, err := api.Page(t.Context(), budgets.View{From: date(time.March, 1), To: date(time.March, 31)})
	if err != nil {
		t.Fatal(err)
	}
	if page.Once.Amount != usd(-5000) {
		t.Fatalf("expected Once -$50 after releasing $50 pool draw, got %v", page.Once.Amount)
	}
}

// TestPoolWeeklyRemovalAndRemoveWithHistoryChronological (P1 #9)
func TestPoolWeeklyRemovalAndRemoveWithHistoryChronological(t *testing.T) {
	f, api := seedPoolBase(t, date(time.March, 1))
	wk := poolDraft("wk-pool", "groceries", 10000, budgets.RolloverPool)
	wk.Period = budgets.Weekly
	if _, err := api.Add(t.Context(), wk); err != nil {
		t.Fatal(err)
	}
	f.Clock.Set(date(time.March, 15))
	if _, err := api.Remove(t.Context(), "wk-pool", stamps(t, api)["wk-pool"]); err != nil {
		t.Fatal(err)
	}
	page, err := api.Page(t.Context(), budgets.View{From: date(time.March, 1), To: date(time.March, 31)})
	if err != nil {
		t.Fatal(err)
	}
	if pc := poolCurrency(t, page.OverflowPool, "USD"); pc.Contributed.Amount < 10000 {
		t.Fatalf("expected weekly removal to preserve Week 1 settled $100, got %+v", pc)
	}

	// RemoveWithHistory refuses deleting Feb contributor whose credit funded Mar draw even when Apr adds larger surplus.
	f2, api2 := seedPoolBase(t, date(time.February, 1))
	for _, d := range []budgets.Draft{
		poolDraft("feb-contrib", "groceries", 10000, budgets.RolloverPool),
		poolDraft("dining", "dining", 10000, budgets.RolloverReset),
	} {
		if _, err := api2.Add(t.Context(), d); err != nil {
			t.Fatal(err)
		}
	}
	f2.Clock.Set(date(time.March, 10))
	if _, err := api2.Cover(t.Context(), budgets.Cover{
		Day: date(time.March, 10), PoolStamps: poolStampsFor(t, api2, date(time.March, 10)),
		Moves: []budgets.Move{{ToID: "dining", Stamp: stamps(t, api2)["dining"], FromPool: usd(8000)}},
	}); err != nil {
		t.Fatal(err)
	}
	f2.Clock.Set(date(time.April, 1))
	if _, err := api2.Add(t.Context(), poolDraft("apr-contrib", "travel", 30000, budgets.RolloverPool)); err != nil {
		t.Fatal(err)
	}
	f2.Clock.Set(date(time.May, 5))
	if _, err := api2.RemoveWithHistory(t.Context(), "feb-contrib", stamps(t, api2)["feb-contrib"]); !slices.Contains(codes(err), budgets.ProblemPoolUsed) {
		t.Fatalf("expected ProblemPoolUsed on RemoveWithHistory for Feb contributor, got %v", err)
	}
}

// TestMethodFlexSuspendsNewPoolSettlements (P1 #10)
func TestMethodFlexSuspendsNewPoolSettlements(t *testing.T) {
	f, api := seedPoolBase(t, date(time.February, 1))
	if _, err := api.Add(t.Context(), poolDraft("pool-g", "groceries", 10000, budgets.RolloverPool)); err != nil {
		t.Fatal(err)
	}
	f.Clock.Set(date(time.March, 15))
	if _, err := api.SetMethod(t.Context(), budgets.Flex); err != nil {
		t.Fatal(err)
	}
	f.Clock.Set(date(time.April, 15))
	page, err := api.Page(t.Context(), budgets.View{From: date(time.April, 1), To: date(time.April, 30)})
	if err != nil {
		t.Fatal(err)
	}
	// Feb's $100 stays in pool; Mar's $100 must NOT settle while Flex is active.
	if pc := poolCurrency(t, page.OverflowPool, "USD"); pc.Contributed != usd(10000) || pc.Available != usd(10000) {
		t.Fatalf("expected Feb $100 kept and Mar suspended under Flex, got %+v", pc)
	}
}

// TestPoolYearAllCadencesAndHistoricalDirection (P1 #11)
func TestPoolYearAllCadencesAndHistoricalDirection(t *testing.T) {
	f, api := seedPoolBase(t, date(time.February, 1))
	wk := poolDraft("wk-dining", "dining", 10000, budgets.RolloverReset)
	wk.Period = budgets.Weekly
	for _, d := range []budgets.Draft{
		poolDraft("contrib", "groceries", 20000, budgets.RolloverPool),
		wk,
	} {
		if _, err := api.Add(t.Context(), d); err != nil {
			t.Fatal(err)
		}
	}
	f.Clock.Set(date(time.March, 15))
	if _, err := api.Cover(t.Context(), budgets.Cover{
		Day: date(time.March, 15), PoolStamps: poolStampsFor(t, api, date(time.March, 15)),
		Moves: []budgets.Move{{ToID: "wk-dining", Stamp: stamps(t, api)["wk-dining"], FromPool: usd(4000)}},
	}); err != nil {
		t.Fatal(err)
	}
	// Switch wk-dining to saving in April (with Reset mode).
	f.Clock.Set(date(time.April, 5))
	fm := form(t, api, "wk-dining", date(time.April, 5))
	fm.Saving = true
	if _, err := api.Edit(t.Context(), budgets.Edit{Draft: fm.Draft, Stamp: fm.Stamp}); err != nil {
		t.Fatal(err)
	}
	yr, err := api.Year(t.Context(), 2026, "")
	if err != nil {
		t.Fatal(err)
	}
	if yr.Months[2].PoolCovered != usd(4000) {
		t.Fatalf("expected Year March PoolCovered $40 for weekly budget later switched to saving, got %v", yr.Months[2].PoolCovered)
	}
}

// TestPoolStampsRequiredAndInvalidatedByContributionChange (P1 #12)
func TestPoolStampsRequiredAndInvalidatedByContributionChange(t *testing.T) {
	f, api := seedPoolBase(t, date(time.February, 1))
	for _, d := range []budgets.Draft{
		poolDraft("contrib", "groceries", 10000, budgets.RolloverPool),
		poolDraft("dining", "dining", 10000, budgets.RolloverReset),
	} {
		if _, err := api.Add(t.Context(), d); err != nil {
			t.Fatal(err)
		}
	}
	f.Clock.Set(date(time.March, 15))
	// Nil PoolStamps refused with ErrConflict.
	if _, err := api.Cover(t.Context(), budgets.Cover{
		Day:   date(time.March, 15),
		Moves: []budgets.Move{{ToID: "dining", Stamp: stamps(t, api)["dining"], FromPool: usd(5000)}},
	}); !errors.Is(err, kernel.ErrConflict) {
		t.Fatalf("expected ErrConflict for nil PoolStamps, got %v", err)
	}
	offer, err := api.CoverOffer(t.Context(), budgets.CoverAsk{
		Day: date(time.March, 15), PoolOnly: true, To: map[string]money.Money{"dining": usd(5000)},
	})
	if err != nil {
		t.Fatal(err)
	}
	// Historical spending drops pool from $100 to $80 (still enough for $50 draw), invalidating earlier PoolStamps.
	kerneltest.Seed(t, f, kernel.Transactions, spend("feb-edit", "groceries", date(time.February, 10), 2000))
	if _, err := api.Cover(t.Context(), budgets.Cover{
		Day: date(time.March, 15), PoolStamps: offer.PoolStamps,
		Moves: []budgets.Move{{ToID: "dining", Stamp: stamps(t, api)["dining"], FromPool: usd(5000)}},
	}); !errors.Is(err, kernel.ErrConflict) {
		t.Fatalf("expected ErrConflict after contribution changed from $100 to $80, got %v", err)
	}
}

// TestPoolKernelUIBreakdowns (P1 #17, P2 #18, P2 #19, P2 #20)
func TestPoolKernelUIBreakdowns(t *testing.T) {
	f, api := seedPoolBase(t, date(time.February, 1))
	for _, d := range []budgets.Draft{
		poolDraft("contrib", "groceries", 10000, budgets.RolloverPool),
		poolDraft("dining", "dining", 10000, budgets.RolloverReset),
	} {
		if _, err := api.Add(t.Context(), d); err != nil {
			t.Fatal(err)
		}
	}
	f.Clock.Set(date(time.March, 15))
	// Only a future bill (ShortForBills, NOT OverLimit) -> CanCoverOver must be false.
	kerneltest.Seed(t, f, kernel.Recurring, domain.Recurring{
		ID: "bill", Label: "Dinner Bill", Amount: usd(-12000), Cadence: domain.CadenceMonthly,
		NextDue: date(time.March, 25), CategoryID: "dining", AccountID: "checking", CreatedAt: date(time.January, 1),
	})
	page, err := api.Page(t.Context(), budgets.View{From: date(time.March, 1), To: date(time.March, 31)})
	if err != nil {
		t.Fatal(err)
	}
	if pc := poolCurrency(t, page.OverflowPool, "USD"); pc.CanCoverOver {
		t.Fatalf("expected CanCoverOver false when only ShortForBills exists")
	}
	// Draw $10 from pool + unfunded $90 raise -> Limit $200, CushionBase $190, OtherRaised $90.
	ps := poolStampsFor(t, api, date(time.March, 15))
	if _, err := api.Cover(t.Context(), budgets.Cover{
		Day: date(time.March, 15), PoolStamps: ps,
		Moves: []budgets.Move{{ToID: "dining", Stamp: stamps(t, api)["dining"], FromPool: usd(1000)}},
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := api.Raise(t.Context(), budgets.Raise{
		ID: "dining", Stamp: stamps(t, api)["dining"], Day: date(time.March, 15), Amount: usd(9000),
	}); err != nil {
		t.Fatal(err)
	}
	// Push dining over limit to check CanCoverOver == true and CoverOffer.PoolDraws.
	kerneltest.Seed(t, f, kernel.Transactions, spend("over", "dining", date(time.March, 12), 22000))
	page, err = api.Page(t.Context(), budgets.View{From: date(time.March, 1), To: date(time.March, 31)})
	if err != nil {
		t.Fatal(err)
	}
	if pc := poolCurrency(t, page.OverflowPool, "USD"); !pc.CanCoverOver {
		t.Fatalf("expected CanCoverOver true when OverLimit exists")
	}
	var dining budgets.Line
	for _, l := range page.Budgets {
		if l.ID == "dining" {
			dining = l
		}
	}
	if dining.Limit != usd(20000) || dining.CushionBase != usd(19000) || dining.OtherRaised != usd(9000) {
		t.Fatalf("expected Limit $200 / CushionBase $190 / OtherRaised $90, got %+v", dining)
	}
	if page.Whole == nil || page.Whole.CushionBase != usd(29000) {
		t.Fatalf("expected Whole.CushionBase $290, got %+v", page.Whole)
	}
	offer, err := api.CoverOffer(t.Context(), budgets.CoverAsk{Day: date(time.March, 15), PoolOnly: true})
	if err != nil {
		t.Fatal(err)
	}
	if len(offer.PoolDraws) != 1 || offer.PoolDraws[0].Currency != "USD" ||
		offer.PoolDraws[0].Drawn != usd(2000) || offer.PoolDraws[0].Available != usd(9000) || offer.PoolDraws[0].Remaining != usd(7000) {
		t.Fatalf("unexpected PoolDraws: %+v", offer.PoolDraws)
	}
	// Permanently remove dining -> BudgetRemoved true on RecentDraws.
	if _, err := api.RemoveWithHistory(t.Context(), "dining", stamps(t, api)["dining"]); err != nil {
		t.Fatal(err)
	}
	page, err = api.Page(t.Context(), budgets.View{From: date(time.March, 1), To: date(time.March, 31)})
	if err != nil {
		t.Fatal(err)
	}
	// RemoveWithHistory deletes dining's draws; simulate an orphaned draw to verify BudgetRemoved flag.
	if _, err := f.Kernel.Do(t.Context(), kernel.Command{
		Name: "test.orphanDraw", Needs: kernel.EditRecords,
		Plan: func(tx *kernel.Tx) error {
			raw, _ := json.Marshal(domain.OverflowPoolLedger{Currency: "USD", Draws: []domain.OverflowDraw{{
				ID: "orphan", BudgetID: "gone", BudgetName: "Gone", PeriodStart: "2026-03-01", At: date(time.March, 15), AmountMinor: 100,
			}}})
			return kernel.SetValue(tx, kernel.Values, "cashflux:budgets:overflow-pool:USD", string(raw))
		},
	}); err != nil {
		t.Fatal(err)
	}
	page, err = api.Page(t.Context(), budgets.View{From: date(time.March, 1), To: date(time.March, 31)})
	if err != nil {
		t.Fatal(err)
	}
	if len(page.OverflowPool.RecentDraws) != 1 || !page.OverflowPool.RecentDraws[0].BudgetRemoved {
		t.Fatalf("expected BudgetRemoved true for deleted budget draw, got %+v", page.OverflowPool.RecentDraws)
	}
}
