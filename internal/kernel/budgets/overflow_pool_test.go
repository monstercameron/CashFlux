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

func poolDraft(id, cat string, amt int64, mode budgets.RolloverMode) budgets.Draft {
	return budgets.Draft{
		ID: id, Name: id, OwnerID: budgets.Shared, CategoryIDs: []string{cat},
		Period: budgets.Monthly, Amount: usd(amt), RolloverMode: mode,
		CarryOver: mode == budgets.RolloverCategory,
	}
}

func seedPoolBase(t *testing.T, now time.Time) (*kerneltest.Fixture, budgets.API) {
	t.Helper()
	f := kerneltest.New(t)
	f.Clock.Set(now)
	kerneltest.Seed(t, f, kernel.Categories,
		domain.Category{ID: "groceries", Name: "Groceries", Kind: domain.KindExpense},
		domain.Category{ID: "dining", Name: "Dining", Kind: domain.KindExpense},
		domain.Category{ID: "fuel", Name: "Fuel", Kind: domain.KindExpense},
		domain.Category{ID: "travel", Name: "Travel", Kind: domain.KindExpense},
		domain.Category{ID: "fun", Name: "Fun", Kind: domain.KindExpense},
		domain.Category{ID: "salary", Name: "Salary", Kind: domain.KindIncome},
	)
	kerneltest.Seed(t, f, kernel.Accounts,
		domain.Account{ID: "checking", Name: "Checking", Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "USD"},
		domain.Account{ID: "savings", Name: "Savings", Class: domain.ClassAsset, Type: domain.TypeSavings, Currency: "USD"},
		domain.Account{ID: "euros", Name: "Euros", Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "EUR"},
	)
	return f, budgets.New(f.Kernel)
}

func poolStampsFor(t *testing.T, api budgets.API, day time.Time) map[string]kernel.Stamp {
	t.Helper()
	offer, err := api.CoverOffer(t.Context(), budgets.CoverAsk{Day: day, PoolOnly: true})
	if err != nil {
		t.Fatal(err)
	}
	return offer.PoolStamps
}

func poolCurrency(t *testing.T, pool *budgets.OverflowPool, cur string) budgets.OverflowPoolCurrency {
	t.Helper()
	if pool == nil {
		t.Fatalf("expected OverflowPool with %s, got nil", cur)
	}
	for _, c := range pool.Currencies {
		if c.Currency == cur {
			return c
		}
	}
	t.Fatalf("currency %s not found in pool %+v", cur, pool.Currencies)
	return budgets.OverflowPoolCurrency{}
}

func TestPoolFourWayConservationAndOverspendNetting(t *testing.T) {
	// Start in February 2026, inspect closed February from March 15 2026.
	f, api := seedPoolBase(t, date(time.February, 1))
	for _, d := range []budgets.Draft{
		poolDraft("cat-keep", "travel", 10000, budgets.RolloverCategory),
		poolDraft("pool-groceries", "groceries", 20000, budgets.RolloverPool),
		poolDraft("reset-fuel", "fuel", 10000, budgets.RolloverReset),
		poolDraft("reset-fun", "fun", 10000, budgets.RolloverReset),
	} {
		if _, err := api.Add(t.Context(), d); err != nil {
			t.Fatal(err)
		}
	}
	// Travel leaves $40 (category). Groceries leaves $100 (pool). Fuel overspends $80 (reset). Fun leaves $50 (reset).
	// Unfunded $30 raise on Fun enters Added.
	kerneltest.Seed(t, f, kernel.Transactions,
		spend("t1", "travel", date(time.February, 5), 6000),
		spend("t2", "groceries", date(time.February, 6), 10000),
		spend("t3", "fuel", date(time.February, 7), 18000),
		spend("t4", "fun", date(time.February, 8), 5000),
	)
	if _, err := api.Raise(t.Context(), budgets.Raise{
		ID: "reset-fun", Stamp: stamps(t, api)["reset-fun"], Day: date(time.February, 10), Amount: usd(3000),
	}); err != nil {
		t.Fatal(err)
	}
	f.Clock.Set(date(time.March, 15))
	cl, err := api.Closing(t.Context(), date(time.February, 1), "")
	if err != nil {
		t.Fatal(err)
	}
	// Left = (100+200+100+100+30) - (60+100+180+50) = 530 - 390 = 140.
	// Stays = 40. Residual = 100. Added = min(30, 100) = 30. FundedResidual = 70.
	// PoolEligible = 100. Pooled = min(100, 70) = 70. Goes = 0.
	if cl.Left.Amount != usd(14000) || cl.Stays.Amount != usd(4000) || cl.Added.Amount != usd(3000) || cl.Pooled.Amount != usd(7000) || cl.Goes.Amount != usd(0) {
		t.Fatalf("unexpected closing: %+v", cl)
	}
	sum := cl.Stays.Amount.Amount + cl.Pooled.Amount.Amount + cl.Goes.Amount.Amount + cl.Added.Amount.Amount
	if sum != cl.Left.Amount.Amount {
		t.Fatalf("conservation violated: %d != %d", sum, cl.Left.Amount.Amount)
	}

	// Pure overspend netting check: Groceries $100 left + Fuel $80 over -> Pool $20.
	f2, api2 := seedPoolBase(t, date(time.February, 1))
	for _, d := range []budgets.Draft{
		poolDraft("g", "groceries", 10000, budgets.RolloverPool),
		poolDraft("fl", "fuel", 10000, budgets.RolloverReset),
	} {
		if _, err := api2.Add(t.Context(), d); err != nil {
			t.Fatal(err)
		}
	}
	kerneltest.Seed(t, f2, kernel.Transactions, spend("tf", "fuel", date(time.February, 5), 18000))
	f2.Clock.Set(date(time.March, 15))
	page, err := api2.Page(t.Context(), budgets.View{From: date(time.March, 1), To: date(time.March, 31)})
	if err != nil {
		t.Fatal(err)
	}
	pc := poolCurrency(t, page.OverflowPool, "USD")
	if pc.Contributed != usd(2000) || pc.Available != usd(2000) {
		t.Fatalf("expected pool $20 after $80 overspend netting, got %+v", pc)
	}
}

func TestPoolOverlappingCategoriesChargedOnce(t *testing.T) {
	f, api := seedPoolBase(t, date(time.February, 1))
	for _, b := range []domain.Budget{
		{ID: "b-cat", Name: "b-cat", Scope: domain.ScopeShared, OwnerID: budgets.Shared, CategoryID: "groceries", Period: domain.PeriodMonthly, Limit: usd(10000), Rollover: true, RolloverMode: domain.RolloverCategory, EffectiveFrom: date(time.February, 1), RolloverStart: date(time.February, 1)},
		{ID: "b-pool", Name: "b-pool", Scope: domain.ScopeShared, OwnerID: budgets.Shared, CategoryID: "groceries", Period: domain.PeriodMonthly, Limit: usd(10000), RolloverMode: domain.RolloverPool, EffectiveFrom: date(time.February, 1), RolloverStart: date(time.February, 1)},
		{ID: "b-reset", Name: "b-reset", Scope: domain.ScopeShared, OwnerID: budgets.Shared, CategoryID: "groceries", Period: domain.PeriodMonthly, Limit: usd(10000), RolloverMode: domain.RolloverReset, EffectiveFrom: date(time.February, 1), RolloverStart: date(time.February, 1)},
	} {
		kerneltest.Seed(t, f, kernel.Budgets, b)
	}
	// Shared $40 expense in groceries is charged once (to category rollover first).
	kerneltest.Seed(t, f, kernel.Transactions, spend("ov1", "groceries", date(time.February, 10), 4000))
	f.Clock.Set(date(time.March, 15))
	cl, err := api.Closing(t.Context(), date(time.February, 1), "")
	if err != nil {
		t.Fatal(err)
	}
	if cl.Stays.Amount != usd(6000) || cl.Pooled.Amount != usd(10000) || cl.Goes.Amount != usd(10000) || cl.Left.Amount != usd(26000) {
		t.Fatalf("overlapping categories double-charged: %+v", cl)
	}
}

func TestPoolExcludesTransfersSetAsideAndUnfundedTopups(t *testing.T) {
	f, api := seedPoolBase(t, date(time.February, 1))
	if _, err := api.Add(t.Context(), poolDraft("pool-g", "groceries", 20000, budgets.RolloverPool)); err != nil {
		t.Fatal(err)
	}
	// Unfunded $50 raise on pool-g must not enter pool.
	if _, err := api.Raise(t.Context(), budgets.Raise{
		ID: "pool-g", Stamp: stamps(t, api)["pool-g"], Day: date(time.February, 5), Amount: usd(5000),
	}); err != nil {
		t.Fatal(err)
	}
	// Recurring bill paid by outgoing transfer ($40) + annual smoothed bill setting aside $10/mo in February.
	kerneltest.Seed(t, f, kernel.Recurring,
		domain.Recurring{
			ID: "r-xfer", Label: "Monthly Transfer", Amount: usd(-4000), Cadence: domain.CadenceMonthly,
			NextDue: date(time.February, 15), CategoryID: "groceries", AccountID: "checking",
			PaysAccountID: "savings", CreatedAt: date(time.January, 1),
		},
		domain.Recurring{
			ID: "r-annual", Label: "Annual Fee", Amount: usd(-12000), Cadence: domain.CadenceYearly,
			NextDue: date(time.December, 1), FirstDue: date(time.January, 1), CategoryID: "groceries",
			AccountID: "checking", SmoothIntoBudgets: true, CreatedAt: date(time.January, 1),
		},
	)
	kerneltest.Seed(t, f, kernel.Transactions,
		domain.Transaction{ID: "xfer-out", Date: date(time.February, 15), AccountID: "checking", TransferAccountID: "savings", TransferGroupID: "tg1", Amount: usd(-4000)},
		domain.Transaction{ID: "xfer-in", Date: date(time.February, 15), AccountID: "savings", TransferAccountID: "checking", TransferGroupID: "tg1", Amount: usd(4000)},
	)
	f.Clock.Set(date(time.March, 15))
	cl, err := api.Closing(t.Context(), date(time.February, 1), "")
	if err != nil {
		t.Fatal(err)
	}
	if cl.Pooled.Amount.Amount >= 20000 {
		t.Fatalf("expected transfer-paid bill and set-aside to reduce pool below $200, got %+v", cl)
	}
	if cl.Added.Amount != usd(5000) {
		t.Fatalf("expected unfunded $50 raise in Added, got %+v", cl)
	}
	if cl.Stays.Amount.Amount+cl.Pooled.Amount.Amount+cl.Goes.Amount.Amount+cl.Added.Amount.Amount != cl.Left.Amount.Amount {
		t.Fatalf("4-way conservation failed: %+v", cl)
	}
}

func TestPoolFirstCoverOfferExecutionLineYearAndUndoRedo(t *testing.T) {
	f, api := seedPoolBase(t, date(time.February, 1))
	for _, d := range []budgets.Draft{
		poolDraft("pool-g", "groceries", 20000, budgets.RolloverPool),
		poolDraft("dining", "dining", 10000, budgets.RolloverReset),
		poolDraft("donor", "travel", 30000, budgets.RolloverReset),
	} {
		if _, err := api.Add(t.Context(), d); err != nil {
			t.Fatal(err)
		}
	}
	// February leaves $60 in pool-g ($200 - $140).
	kerneltest.Seed(t, f, kernel.Transactions,
		spend("feb-g", "groceries", date(time.February, 10), 14000),
		spend("feb-d", "dining", date(time.February, 10), 10000),
		spend("feb-t", "travel", date(time.February, 10), 30000),
	)
	// March: dining overspends by $100 ($200 spent vs $100 limit).
	f.Clock.Set(date(time.March, 15))
	kerneltest.Seed(t, f, kernel.Transactions, spend("mar-d", "dining", date(time.March, 5), 20000))

	// PoolOnly offer returns $60 from pool and $40 short, while still reporting available donor Sources.
	only, err := api.CoverOffer(t.Context(), budgets.CoverAsk{Day: date(time.March, 15), PoolOnly: true})
	if err != nil {
		t.Fatal(err)
	}
	if only.PoolUsed.Amount != usd(6000) || only.Total.Amount != usd(6000) || only.Short.Amount != usd(4000) || len(only.Moves) != 1 || only.Moves[0].FromPool != usd(6000) || len(only.Moves[0].From) != 0 {
		t.Fatalf("unexpected PoolOnly offer: %+v", only)
	}
	if len(only.Sources) == 0 || !slices.ContainsFunc(only.Sources, func(s budgets.Source) bool {
		return s.ID == "donor" && s.Free.IsPositive() && s.Gives.IsZero() && !s.Chosen
	}) {
		t.Fatalf("expected PoolOnly offer to still list available unchosen donor sources, got %+v", only.Sources)
	}

	// UsePool combines $60 from pool + $40 from donor in ONE Move.
	combined, err := api.CoverOffer(t.Context(), budgets.CoverAsk{Day: date(time.March, 15), UsePool: true})
	if err != nil {
		t.Fatal(err)
	}
	if len(combined.Moves) != 1 || combined.Moves[0].FromPool != usd(6000) || combined.Moves[0].From["donor"] != usd(4000) || combined.PoolUsed.Amount != usd(6000) || combined.Total.Amount != usd(10000) || combined.Short.Amount != usd(0) {
		t.Fatalf("unexpected combined UsePool offer: %+v", combined)
	}

	// Stale PoolStamps must be refused with ErrConflict.
	if _, err := api.Cover(t.Context(), budgets.Cover{
		Day: date(time.March, 15), Moves: combined.Moves, PoolStamps: map[string]kernel.Stamp{"USD": "stale-stamp"},
	}); !errors.Is(err, kernel.ErrConflict) {
		t.Fatalf("expected ErrConflict for stale PoolStamps, got %v", err)
	}

	// Execute first draw ($40 from pool), then second draw ($20 from pool).
	diningStamp := stamps(t, api)["dining"]
	r1, err := api.Cover(t.Context(), budgets.Cover{
		Day: date(time.March, 15), PoolStamps: combined.PoolStamps,
		Moves: []budgets.Move{{ToID: "dining", Stamp: diningStamp, FromPool: usd(4000), From: map[string]money.Money{"donor": usd(2000)}}},
	})
	if err != nil {
		t.Fatal(err)
	}
	page, err := api.Page(t.Context(), budgets.View{From: date(time.March, 1), To: date(time.March, 31)})
	if err != nil {
		t.Fatal(err)
	}
	pc := poolCurrency(t, page.OverflowPool, "USD")
	if pc.Contributed != usd(6000) || pc.Drawn != usd(4000) || pc.Available != usd(2000) {
		t.Fatalf("unexpected pool after draw 1: %+v", pc)
	}
	foundLine := false
	for _, l := range page.Budgets {
		if l.ID == "dining" {
			foundLine = true
			if l.PoolCovered != usd(4000) {
				t.Fatalf("expected dining Line.PoolCovered $40, got %v", l.PoolCovered)
			}
		}
	}
	if !foundLine {
		t.Fatal("dining line missing")
	}
	year, err := api.Year(t.Context(), 2026, "")
	if err != nil {
		t.Fatal(err)
	}
	if year.Months[2].PoolCovered != usd(4000) {
		t.Fatalf("expected Year March PoolCovered $40, got %v", year.Months[2].PoolCovered)
	}

	// Second draw modifies cashflux:budgets:overflow-pool:USD.
	diningStamp = stamps(t, api)["dining"]
	r2, err := api.Cover(t.Context(), budgets.Cover{
		Day: date(time.March, 15), PoolStamps: poolStampsFor(t, api, date(time.March, 15)),
		Moves: []budgets.Move{{ToID: "dining", Stamp: diningStamp, FromPool: usd(2000)}},
	})
	if err != nil {
		t.Fatal(err)
	}
	// Undoing draw 1 while draw 2 is on top must be refused!
	if _, err := f.Kernel.Undo(t.Context(), r1); err == nil {
		t.Fatal("expected Undo of draw 1 to be refused after draw 2 modified pool ledger")
	}
	// Undo draw 2 succeeds cleanly, then Redo restores it.
	u2, err := f.Kernel.Undo(t.Context(), r2)
	if err != nil {
		t.Fatalf("undo draw 2: %v", err)
	}
	page, err = api.Page(t.Context(), budgets.View{From: date(time.March, 1), To: date(time.March, 31)})
	if err != nil {
		t.Fatal(err)
	}
	if got := poolCurrency(t, page.OverflowPool, "USD").Available; got != usd(2000) {
		t.Fatalf("expected $20 available after undoing draw 2, got %v", got)
	}
	if _, err := f.Kernel.Undo(t.Context(), u2); err != nil {
		t.Fatalf("redo draw 2: %v", err)
	}
	page, err = api.Page(t.Context(), budgets.View{From: date(time.March, 1), To: date(time.March, 31)})
	if err != nil {
		t.Fatal(err)
	}
	if got := poolCurrency(t, page.OverflowPool, "USD").Available; got != usd(0) {
		t.Fatalf("expected $0 available after redoing draw 2, got %v", got)
	}
}

func TestPoolLateEditShortfallAndSubsequentOffset(t *testing.T) {
	f, api := seedPoolBase(t, date(time.February, 1))
	for _, d := range []budgets.Draft{
		poolDraft("pool-g", "groceries", 10000, budgets.RolloverPool),
		poolDraft("dining", "dining", 10000, budgets.RolloverReset),
	} {
		if _, err := api.Add(t.Context(), d); err != nil {
			t.Fatal(err)
		}
	}
	// February leaves $60 in pool-g.
	kerneltest.Seed(t, f, kernel.Transactions, spend("feb-g", "groceries", date(time.February, 5), 4000))
	f.Clock.Set(date(time.March, 15))
	// Draw all $60 in March.
	if _, err := api.Cover(t.Context(), budgets.Cover{
		Day: date(time.March, 15), PoolStamps: poolStampsFor(t, api, date(time.March, 15)),
		Moves: []budgets.Move{{ToID: "dining", Stamp: stamps(t, api)["dining"], FromPool: usd(6000)}},
	}); err != nil {
		t.Fatal(err)
	}
	// Late historical edit adds $40 spending in February -> pool contribution drops to $20 -> shortfall $40!
	kerneltest.Seed(t, f, kernel.Transactions, spend("feb-late", "groceries", date(time.February, 20), 4000))
	page, err := api.Page(t.Context(), budgets.View{From: date(time.March, 1), To: date(time.March, 31)})
	if err != nil {
		t.Fatal(err)
	}
	pc := poolCurrency(t, page.OverflowPool, "USD")
	if pc.Balance != usd(-4000) || pc.Shortfall != usd(4000) || pc.Available != usd(0) {
		t.Fatalf("expected -$40 balance / $40 shortfall / $0 available, got %+v", pc)
	}
	if _, err := api.Cover(t.Context(), budgets.Cover{
		Day: date(time.March, 15), PoolStamps: poolStampsFor(t, api, date(time.March, 15)),
		Moves: []budgets.Move{{ToID: "dining", Stamp: stamps(t, api)["dining"], FromPool: usd(100)}},
	}); !slices.Contains(codes(err), budgets.ProblemPoolShort) {
		t.Fatalf("expected ProblemPoolShort while in shortfall, got %v", err)
	}
	// March contributes $70 -> offsets $40 shortfall leaving $30 available in April.
	kerneltest.Seed(t, f, kernel.Transactions,
		spend("mar-g", "groceries", date(time.March, 5), 3000),
		spend("mar-d", "dining", date(time.March, 5), 16000),
	)
	f.Clock.Set(date(time.April, 5))
	page, err = api.Page(t.Context(), budgets.View{From: date(time.April, 1), To: date(time.April, 30)})
	if err != nil {
		t.Fatal(err)
	}
	pc = poolCurrency(t, page.OverflowPool, "USD")
	if pc.Balance != usd(3000) || pc.Shortfall != usd(0) || pc.Available != usd(3000) {
		t.Fatalf("expected $30 available after April offset, got %+v", pc)
	}
	// Pre-existing March shortfall must not block drawing $20 from April's $30 net balance.
	if _, err := api.Cover(t.Context(), budgets.Cover{
		Day: date(time.April, 5), PoolStamps: poolStampsFor(t, api, date(time.April, 5)),
		Moves: []budgets.Move{{ToID: "dining", Stamp: stamps(t, api)["dining"], FromPool: usd(2000)}},
	}); err != nil {
		t.Fatalf("expected $20 draw on Apr 5 to succeed despite prior March shortfall: %v", err)
	}
	// Drawing $15 more exceeds remaining $10 and must be refused with ProblemPoolShort.
	if _, err := api.Cover(t.Context(), budgets.Cover{
		Day: date(time.April, 5), PoolStamps: poolStampsFor(t, api, date(time.April, 5)),
		Moves: []budgets.Move{{ToID: "dining", Stamp: stamps(t, api)["dining"], FromPool: usd(1500)}},
	}); !slices.Contains(codes(err), budgets.ProblemPoolShort) {
		t.Fatalf("expected ProblemPoolShort drawing $15 more with $10 left, got %v", err)
	}
}

func TestPoolChronologicalSafety(t *testing.T) {
	f, api := seedPoolBase(t, date(time.February, 1))
	for _, d := range []budgets.Draft{
		poolDraft("pool-g", "groceries", 10000, budgets.RolloverPool),
		poolDraft("dining", "dining", 10000, budgets.RolloverReset),
	} {
		if _, err := api.Add(t.Context(), d); err != nil {
			t.Fatal(err)
		}
	}
	// On Feb 28 (last day of February), February has NOT ended yet so pool must still be $0.
	f.Clock.Set(date(time.February, 28))
	febPage, err := api.Page(t.Context(), budgets.View{From: date(time.February, 1), To: date(time.February, 28)})
	if err != nil {
		t.Fatal(err)
	}
	if pc := poolCurrency(t, febPage.OverflowPool, "USD"); pc.Contributed != usd(0) || pc.Available != usd(0) {
		t.Fatalf("expected $0 contributed on Feb 28 before month ends, got %+v", pc)
	}

	// Feb leaves $50 (settles Mar 1), March spends full $100 (leaves $0).
	kerneltest.Seed(t, f, kernel.Transactions,
		spend("feb-g", "groceries", date(time.February, 5), 5000),
		spend("mar-g", "groceries", date(time.March, 5), 10000),
	)
	f.Clock.Set(date(time.April, 10))
	// Draw $40 on April 5.
	if _, err := api.Cover(t.Context(), budgets.Cover{
		Day: date(time.April, 5), PoolStamps: poolStampsFor(t, api, date(time.April, 5)),
		Moves: []budgets.Move{{ToID: "dining", Stamp: stamps(t, api)["dining"], FromPool: usd(4000)}},
	}); err != nil {
		t.Fatal(err)
	}
	// Looking back at March 15: April 5's $40 draw caps what can be backdated to March 15 ($50 - $40 = $10)!
	offer, err := api.CoverOffer(t.Context(), budgets.CoverAsk{
		Day: date(time.March, 15), PoolOnly: true, To: map[string]money.Money{"dining": usd(5000)},
	})
	if err != nil {
		t.Fatal(err)
	}
	i := slices.IndexFunc(offer.Pool, func(c budgets.OverflowPoolCurrency) bool { return c.Currency == "USD" })
	if i < 0 {
		t.Fatalf("USD pool missing in offer: %+v", offer.Pool)
	}
	pc := offer.Pool[i]
	if pc.Contributed != usd(5000) || pc.Available != usd(1000) {
		t.Fatalf("expected $50 contributed and $10 available on March 15, got %+v", pc)
	}
}

func TestPoolRefusalsAndMissingFX(t *testing.T) {
	f, api := seedPoolBase(t, date(time.February, 1))
	for _, d := range []budgets.Draft{
		poolDraft("pool-g", "groceries", 10000, budgets.RolloverPool),
		poolDraft("dining", "dining", 10000, budgets.RolloverReset),
		{ID: "eu-travel", Name: "eu-travel", OwnerID: budgets.Shared, CategoryIDs: []string{"travel"}, Period: budgets.Monthly, Amount: money.New(10000, "EUR"), RolloverMode: budgets.RolloverReset},
	} {
		if _, err := api.Add(t.Context(), d); err != nil {
			t.Fatal(err)
		}
	}
	f.Clock.Set(date(time.March, 15))
	st := stamps(t, api)

	// FromNext refused on pool-mode budget.
	if _, err := api.Cover(t.Context(), budgets.Cover{
		Day: date(time.March, 15), Moves: []budgets.Move{{ToID: "pool-g", Stamp: st["pool-g"], FromNext: usd(1000)}},
	}); !slices.Contains(codes(err), budgets.ProblemFromNext) {
		t.Fatalf("expected ProblemFromNext on pool budget, got %v", err)
	}
	// ForGood refused with FromPool.
	if _, err := api.Cover(t.Context(), budgets.Cover{
		Day: date(time.March, 15), ForGood: true, Moves: []budgets.Move{{ToID: "dining", Stamp: st["dining"], FromPool: usd(1000)}},
	}); !slices.Contains(codes(err), budgets.ProblemPoolPermanent) {
		t.Fatalf("expected ProblemPoolPermanent, got %v", err)
	}
	// Cross-currency FromPool refused.
	if _, err := api.Cover(t.Context(), budgets.Cover{
		Day: date(time.March, 15), Moves: []budgets.Move{{ToID: "eu-travel", Stamp: st["eu-travel"], FromPool: usd(1000)}},
	}); !slices.Contains(codes(err), budgets.ProblemCurrency) {
		t.Fatalf("expected ProblemCurrency, got %v", err)
	}
	// Unrated EUR transaction inside USD pool budget blocks draws in USD.
	kerneltest.Seed(t, f, kernel.Transactions,
		domain.Transaction{ID: "unrated-eur", Date: date(time.February, 10), CategoryID: "groceries", AccountID: "euros", Amount: money.New(-1000, "EUR")},
	)
	if _, err := api.Cover(t.Context(), budgets.Cover{
		Day: date(time.March, 15), PoolStamps: poolStampsFor(t, api, date(time.March, 15)),
		Moves: []budgets.Move{{ToID: "dining", Stamp: st["dining"], FromPool: usd(1000)}},
	}); !slices.Contains(codes(err), budgets.ProblemPoolIncomplete) {
		t.Fatalf("expected ProblemPoolIncomplete when FX rate missing, got %v", err)
	}
	page, err := api.Page(t.Context(), budgets.View{From: date(time.March, 1), To: date(time.March, 31)})
	if err != nil {
		t.Fatal(err)
	}
	if pc := poolCurrency(t, page.OverflowPool, "USD"); pc.Available != usd(0) || !slices.Contains(pc.Missing, "EUR") {
		t.Fatalf("expected USD pool missing EUR and $0 available, got %+v", pc)
	}
	// Saving budget refuses RolloverPool.
	savingPool := poolDraft("save-pool", "salary", 10000, budgets.RolloverPool)
	savingPool.Saving = true
	if _, err := api.Add(t.Context(), savingPool); !slices.Contains(codes(err), budgets.ProblemRolloverMode) {
		t.Fatalf("expected ProblemRolloverMode for saving budget with RolloverPool, got %v", err)
	}
	// Archiving (Remove) a pool contributor in a later month keeps its earlier closed-month contribution.
	f2, api2 := seedPoolBase(t, date(time.February, 1))
	if _, err := api2.Add(t.Context(), poolDraft("old-pool", "groceries", 10000, budgets.RolloverPool)); err != nil {
		t.Fatal(err)
	}
	kerneltest.Seed(t, f2, kernel.Transactions, spend("feb-p", "groceries", date(time.February, 5), 4000))
	f2.Clock.Set(date(time.March, 15))
	if _, err := api2.Remove(t.Context(), "old-pool", stamps(t, api2)["old-pool"]); err != nil {
		t.Fatal(err)
	}
	archPage, err := api2.Page(t.Context(), budgets.View{From: date(time.March, 1), To: date(time.March, 31)})
	if err != nil {
		t.Fatal(err)
	}
	if pc := poolCurrency(t, archPage.OverflowPool, "USD"); pc.Contributed != usd(6000) || pc.Available != usd(6000) {
		t.Fatalf("expected archived contributor's February $60 to remain in pool, got %+v", pc)
	}
}

func TestPoolModeTransitionsEnvelopeAndRemovals(t *testing.T) {
	f, api := seedPoolBase(t, date(time.January, 1))
	if _, err := api.Add(t.Context(), poolDraft("b1", "groceries", 10000, budgets.RolloverCategory)); err != nil {
		t.Fatal(err)
	}
	if _, err := api.Add(t.Context(), poolDraft("b2", "dining", 10000, budgets.RolloverReset)); err != nil {
		t.Fatal(err)
	}
	// Transition Category -> Pool -> Reset -> Category across months.
	for _, step := range []struct {
		day  time.Time
		mode budgets.RolloverMode
	}{
		{date(time.February, 5), budgets.RolloverPool},
		{date(time.March, 5), budgets.RolloverReset},
		{date(time.April, 5), budgets.RolloverCategory},
	} {
		f.Clock.Set(step.day)
		fm := form(t, api, "b1", step.day)
		fm.RolloverMode = step.mode
		if _, err := api.Edit(t.Context(), budgets.Edit{Draft: fm.Draft, Stamp: fm.Stamp}); err != nil {
			t.Fatal(err)
		}
		if got := form(t, api, "b1", step.day).RolloverMode; got != step.mode {
			t.Fatalf("on %s expected mode %s, got %s", step.day.Format(time.DateOnly), step.mode, got)
		}
	}
	// Explicit Pool & Reset survive switching household method to Envelope and back.
	fm := form(t, api, "b1", date(time.April, 5))
	fm.RolloverMode = budgets.RolloverPool
	if _, err := api.Edit(t.Context(), budgets.Edit{Draft: fm.Draft, Stamp: fm.Stamp}); err != nil {
		t.Fatal(err)
	}
	if _, err := api.SetMethod(t.Context(), budgets.Envelope); err != nil {
		t.Fatal(err)
	}
	if got := form(t, api, "b1", date(time.April, 5)).RolloverMode; got != budgets.RolloverPool {
		t.Fatalf("expected RolloverPool preserved under Envelope, got %s", got)
	}
	if got := form(t, api, "b2", date(time.April, 5)).RolloverMode; got != budgets.RolloverReset {
		t.Fatalf("expected RolloverReset preserved under Envelope, got %s", got)
	}

	// Remove reverses active-month pool draw; RemoveWithHistory refuses removing contributor when pool would go negative.
	f2, api2 := seedPoolBase(t, date(time.February, 1))
	for _, d := range []budgets.Draft{
		poolDraft("contrib", "groceries", 10000, budgets.RolloverPool),
		poolDraft("drawer", "dining", 10000, budgets.RolloverReset),
		poolDraft("drawer2", "fun", 10000, budgets.RolloverReset),
	} {
		if _, err := api2.Add(t.Context(), d); err != nil {
			t.Fatal(err)
		}
	}
	f2.Clock.Set(date(time.March, 15))
	if _, err := api2.Cover(t.Context(), budgets.Cover{
		Day: date(time.March, 15), PoolStamps: poolStampsFor(t, api2, date(time.March, 15)),
		Moves: []budgets.Move{{ToID: "drawer", Stamp: stamps(t, api2)["drawer"], FromPool: usd(3000)}},
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := api2.Remove(t.Context(), "drawer", stamps(t, api2)["drawer"]); err != nil {
		t.Fatal(err)
	}
	page, err := api2.Page(t.Context(), budgets.View{From: date(time.March, 1), To: date(time.March, 31)})
	if err != nil {
		t.Fatal(err)
	}
	if pc := poolCurrency(t, page.OverflowPool, "USD"); pc.Drawn != usd(0) || pc.Available != usd(10000) {
		t.Fatalf("expected Remove to reverse active-month pool draw, got %+v", pc)
	}
	// Draw into drawer2, then RemoveWithHistory on contrib must fail with ProblemPoolUsed.
	if _, err := api2.Cover(t.Context(), budgets.Cover{
		Day: date(time.March, 15), PoolStamps: poolStampsFor(t, api2, date(time.March, 15)),
		Moves: []budgets.Move{{ToID: "drawer2", Stamp: stamps(t, api2)["drawer2"], FromPool: usd(3000)}},
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := api2.RemoveWithHistory(t.Context(), "contrib", stamps(t, api2)["contrib"]); !slices.Contains(codes(err), budgets.ProblemPoolUsed) {
		t.Fatalf("expected ProblemPoolUsed on RemoveWithHistory, got %v", err)
	}
	_ = f2
}

func TestPoolLeftoverExclusionAndIncomeConcern(t *testing.T) {
	f, api := seedPoolBase(t, date(time.February, 1))
	for _, d := range []budgets.Draft{
		poolDraft("pool-g", "groceries", 20000, budgets.RolloverPool),
		poolDraft("dining", "dining", 10000, budgets.RolloverReset),
	} {
		if _, err := api.Add(t.Context(), d); err != nil {
			t.Fatal(err)
		}
	}
	f.Clock.Set(date(time.March, 20))
	left, err := api.Leftover(t.Context(), "")
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, b := range left.Budgets {
		if b.ID == "pool-g" {
			found = true
			if b.Excluded != budgets.ExcludedPool {
				t.Fatalf("expected ExcludedPool for pool-g, got %q", b.Excluded)
			}
		}
	}
	if !found {
		t.Fatal("pool-g missing from Leftover.Budgets")
	}

	// Income equals planned ($300), received equals $300, dining gets a $150 pool-covered boost.
	// Because pool-covered boosts are subtracted from unfunded Once, no IncomeLate concern should appear.
	savePrefs(t, f, `{"budgetIncomeMode":"fixed","monthlyIncomeMinor":30000}`)
	kerneltest.Seed(t, f, kernel.Transactions,
		domain.Transaction{ID: "pay", Date: date(time.March, 1), CategoryID: "salary", AccountID: "checking", Amount: usd(30000)},
	)
	if _, err := api.Cover(t.Context(), budgets.Cover{
		Day: date(time.March, 20), PoolStamps: poolStampsFor(t, api, date(time.March, 20)),
		Moves: []budgets.Move{{ToID: "dining", Stamp: stamps(t, api)["dining"], FromPool: usd(15000)}},
	}); err != nil {
		t.Fatal(err)
	}
	page, err := api.Page(t.Context(), budgets.View{From: date(time.March, 1), To: date(time.March, 31)})
	if err != nil {
		t.Fatal(err)
	}
	if !page.Once.Amount.IsZero() {
		t.Fatalf("expected pool-covered boost excluded from Once, got %v", page.Once.Amount)
	}
	for _, c := range page.Concerns {
		if c.Kind == budgets.IncomeLate {
			t.Fatalf("unexpected IncomeLate concern for pool-covered boost: %+v", c)
		}
	}
}
