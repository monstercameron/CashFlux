// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package budgets_test

import (
	"encoding/json"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/budgets"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/webui/webuitest"
)

// poolHousehold creates a clean USD household with no pre-existing February overspending
// so shared overflow pool arithmetic matches the exact amounts in each test.
func poolHousehold(t *testing.T) (*webuitest.App, budgets.API) {
	t.Helper()
	app := webuitest.New(t)
	app.Clock.Set(date(time.March, 15))
	f := app.Fixture
	kerneltest.Seed(t, f, kernel.Categories,
		domain.Category{ID: "hobby", Name: "Hobby", Kind: domain.KindExpense, CategoryClass: domain.ClassFlex},
		domain.Category{ID: "dining", Name: "Dining", Kind: domain.KindExpense, CategoryClass: domain.ClassFlex},
		domain.Category{ID: "travel", Name: "Travel", Kind: domain.KindExpense, CategoryClass: domain.ClassFlex},
		domain.Category{ID: "salary", Name: "Salary", Kind: domain.KindIncome},
	)
	kerneltest.Seed(t, f, kernel.Accounts,
		domain.Account{ID: "checking", Name: "Checking", Type: domain.TypeChecking, Currency: "USD", OwnerID: budgets.Shared})
	kerneltest.Seed(t, f, kernel.Transactions,
		domain.Transaction{ID: "pay-feb", Date: date(time.February, 2), CategoryID: "salary", AccountID: "checking", Amount: usd(400000)},
		domain.Transaction{ID: "pay-mar", Date: date(time.March, 2), CategoryID: "salary", AccountID: "checking", Amount: usd(400000)},
	)
	return app, budgets.New(app.Kernel)
}

func TestPaceBarVisualCushionForCarryOver(t *testing.T) {
	app, api := poolHousehold(t)
	kerneltest.Seed(t, app.Fixture, kernel.Budgets, domain.Budget{
		ID: "hobby", Name: "Hobby", CategoryID: "hobby", OwnerID: budgets.Shared,
		Period: domain.PeriodMonthly, Limit: usd(45000),
		Rollover: true, RolloverMode: domain.RolloverCategory,
		EffectiveFrom: date(time.February, 1), RolloverStart: date(time.February, 1),
	})
	kerneltest.Seed(t, app.Fixture, kernel.Transactions,
		domain.Transaction{ID: "hobby-feb", Date: date(time.February, 10), CategoryID: "hobby", AccountID: "checking", Amount: usd(-33000)},
		domain.Transaction{ID: "hobby-mar", Date: date(time.March, 5), CategoryID: "hobby", AccountID: "checking", Amount: usd(-10000)},
	)

	s := open(t, app, api, "/budgets?month=2026-03")
	s.WaitFor("cushion note and carried limit", has(s,
		"The shaded part before the limit is carried over or covered from the shared overflow pool.",
		"$450.00, plus $120.00 left from February",
	))
	if n := len(s.QueryAll(`[data-bar="hobby"] [data-cushion="true"]`)); n != 1 {
		t.Errorf("expected 1 cushion element on hobby bar, got %d", n)
	}
	if n := len(s.QueryAll(`[data-bar="hobby"] [data-base-mark="true"]`)); n != 1 {
		t.Errorf("expected 1 base mark element on hobby bar, got %d", n)
	}
}

func TestSharedOverflowPoolPanelCoverAndUndo(t *testing.T) {
	app, api := poolHousehold(t)
	kerneltest.Seed(t, app.Fixture, kernel.Budgets,
		domain.Budget{
			ID: "hobby", Name: "Hobby", CategoryID: "hobby", OwnerID: budgets.Shared,
			Period: domain.PeriodMonthly, Limit: usd(20000),
			RolloverMode: domain.RolloverPool, EffectiveFrom: date(time.February, 1), RolloverStart: date(time.February, 1),
		},
		domain.Budget{
			ID: "dining", Name: "Dining", CategoryID: "dining", OwnerID: budgets.Shared,
			Period: domain.PeriodMonthly, Limit: usd(10000),
			RolloverMode: domain.RolloverReset, EffectiveFrom: date(time.February, 1),
		},
	)
	kerneltest.Seed(t, app.Fixture, kernel.Transactions,
		domain.Transaction{ID: "hobby-feb", Date: date(time.February, 10), CategoryID: "hobby", AccountID: "checking", Amount: usd(-10000)},
		domain.Transaction{ID: "dining-feb", Date: date(time.February, 10), CategoryID: "dining", AccountID: "checking", Amount: usd(-10000)},
		domain.Transaction{ID: "dining-mar", Date: date(time.March, 8), CategoryID: "dining", AccountID: "checking", Amount: usd(-16000)},
	)

	s := open(t, app, api, "/budgets?month=2026-03")
	s.WaitFor("shared overflow pool section", has(s,
		"Shared overflow pool",
		"$100.00",
		"Cover overspent",
	))
	s.Press("button", "Cover overspent")
	s.WaitFor("prefilled pool cover drawer", has(s,
		"Shared overflow pool",
		"$60 comes from the shared overflow pool, leaving $40.",
		"Applies to March 2026.",
	))
	inDrawer(s, "Move $60")
	s.WaitFor("covered dining cushion and reduced pool", has(s,
		"plus $60.00 from shared pool",
		"$40.00",
	))
	if n := len(s.QueryAll(`[data-bar="dining"] [data-cushion="true"]`)); n != 1 {
		t.Errorf("expected dining bar to show pool cushion after cover, got %d", n)
	}
	detail := open(t, app, api, "/budgets?month=2026-03&open=dining")
	detail.WaitFor("pool covered line in detail drawer", has(detail, "From shared overflow pool", "$60.00"))
	s.Press("button", "Undo")
	s.WaitFor("pool returns to $100 after undo", has(s, "$100.00"))
	if n := len(s.QueryAll(`[data-bar="dining"] [data-cushion="true"]`)); n != 0 {
		t.Errorf("expected dining cushion cleared after undo, got %d", n)
	}
}

func TestRolloverThreeWayFormSelection(t *testing.T) {
	app, api := household(t)
	app.Clock.Set(date(time.March, 15))
	s := open(t, app, api, "/budgets?month=2026-03&edit=food")
	s.WaitFor("rollover radio group", has(s,
		"When a period ends",
		"Reset each period",
		"Keep it in this category",
		"Share what is left",
	))
	if strings.Contains(s.Text(), "At most this many periods") {
		t.Errorf("carry limit should be hidden when mode is Reset:\n%s", s.Text())
	}
	s.Press("radio", "Keep it in this category")
	s.WaitFor("carry limit shown for category mode", has(s, "At most this many periods"))
	s.Press("radio", "Share what is left")
	s.WaitFor("carry limit hidden again for pool mode", func() bool {
		return !strings.Contains(s.Text(), "At most this many periods")
	})
	inDrawer(s, "Save changes")
	s.WaitFor("saved", has(s, "Changes saved"))
	s.WaitFor("row note for pool", has(s, "Unused goes to shared pool"))
	detail := open(t, app, api, "/budgets?month=2026-03&open=food")
	detail.WaitFor("detail drawer rollover value", has(detail, "Share unused in overflow pool"))
}

func TestPoolShortfallShowsAndDisablesMoveSource(t *testing.T) {
	app, api := poolHousehold(t)
	kerneltest.Seed(t, app.Fixture, kernel.Budgets,
		domain.Budget{
			ID: "hobby", Name: "Hobby", CategoryID: "hobby", OwnerID: budgets.Shared,
			Period: domain.PeriodMonthly, Limit: usd(20000),
			RolloverMode: domain.RolloverPool, EffectiveFrom: date(time.February, 1), RolloverStart: date(time.February, 1),
		},
		domain.Budget{
			ID: "dining", Name: "Dining", CategoryID: "dining", OwnerID: budgets.Shared,
			Period: domain.PeriodMonthly, Limit: usd(10000),
			RolloverMode: domain.RolloverReset, EffectiveFrom: date(time.February, 1),
		},
	)
	kerneltest.Seed(t, app.Fixture, kernel.Transactions,
		domain.Transaction{ID: "hobby-feb", Date: date(time.February, 10), CategoryID: "hobby", AccountID: "checking", Amount: usd(-10000)},
		domain.Transaction{ID: "dining-feb", Date: date(time.February, 10), CategoryID: "dining", AccountID: "checking", Amount: usd(-10000)},
		domain.Transaction{ID: "dining-mar", Date: date(time.March, 8), CategoryID: "dining", AccountID: "checking", Amount: usd(-16000)},
	)
	offer, err := api.CoverOffer(t.Context(), budgets.CoverAsk{
		Day: date(time.March, 15), To: map[string]money.Money{"dining": usd(6000)}, PoolOnly: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := api.Cover(t.Context(), budgets.Cover{
		Day: date(time.March, 15), Moves: offer.Moves, PoolStamps: offer.PoolStamps,
	}); err != nil {
		t.Fatal(err)
	}
	// Late February spending drops Hobby's contribution from $100 to $20, creating a -$40 shortfall.
	kerneltest.Seed(t, app.Fixture, kernel.Transactions,
		domain.Transaction{ID: "hobby-feb-late", Date: date(time.February, 25), CategoryID: "hobby", AccountID: "checking", Amount: usd(-8000)},
	)

	s := open(t, app, api, "/budgets?month=2026-03")
	s.WaitFor("shortfall shown in pool section", has(s, "Shared overflow pool", "$40 short"))

	// Seed a new overspent amount so Move money opens and shows the pool option disabled.
	kerneltest.Seed(t, app.Fixture, kernel.Transactions,
		domain.Transaction{ID: "dining-mar-2", Date: date(time.March, 12), CategoryID: "dining", AccountID: "checking", Amount: usd(-2000)},
	)
	mv := open(t, app, api, "/budgets?month=2026-03&cover=dining")
	mv.WaitFor("pool option disabled with shortfall", has(mv, "Unavailable until the shortfall is cleared."))
	radio := mv.Find("radio", "Shared overflow pool")
	_, hasDisabled := radio.Attr("disabled")
	aria, _ := radio.Attr("aria-disabled")
	if !hasDisabled && aria != "true" {
		t.Errorf("expected 'Shared overflow pool' radio to be disabled during shortfall")
	}
}

func TestCloseMonthThreeWayBreakdown(t *testing.T) {
	app, api := household(t)
	app.Clock.Set(date(time.March, 15))
	kerneltest.Seed(t, app.Fixture, kernel.Categories,
		domain.Category{ID: "hobby", Name: "Hobby", Kind: domain.KindExpense, CategoryClass: domain.ClassFlex},
		domain.Category{ID: "travel", Name: "Travel", Kind: domain.KindExpense, CategoryClass: domain.ClassFlex},
		domain.Category{ID: "music", Name: "Music", Kind: domain.KindExpense, CategoryClass: domain.ClassFlex},
	)
	kerneltest.Seed(t, app.Fixture, kernel.Budgets,
		domain.Budget{
			ID: "hobby", Name: "Hobby", CategoryID: "hobby", OwnerID: budgets.Shared,
			Period: domain.PeriodMonthly, Limit: usd(20000),
			Rollover: true, RolloverMode: domain.RolloverCategory,
			EffectiveFrom: date(time.February, 1), RolloverStart: date(time.February, 1),
		},
		domain.Budget{
			ID: "travel", Name: "Travel", CategoryID: "travel", OwnerID: budgets.Shared,
			Period: domain.PeriodMonthly, Limit: usd(20000),
			RolloverMode:  domain.RolloverPool,
			EffectiveFrom: date(time.February, 1), RolloverStart: date(time.February, 1),
		},
		domain.Budget{
			ID: "music", Name: "Music", CategoryID: "music", OwnerID: budgets.Shared,
			Period: domain.PeriodMonthly, Limit: usd(20000),
			RolloverMode: domain.RolloverReset, EffectiveFrom: date(time.February, 1),
		},
	)
	kerneltest.Seed(t, app.Fixture, kernel.Transactions,
		domain.Transaction{ID: "hobby-feb", Date: date(time.February, 10), CategoryID: "hobby", AccountID: "checking", Amount: usd(-14000)},
		domain.Transaction{ID: "travel-feb", Date: date(time.February, 10), CategoryID: "travel", AccountID: "checking", Amount: usd(-11000)},
		domain.Transaction{ID: "music-feb", Date: date(time.February, 10), CategoryID: "music", AccountID: "checking", Amount: usd(-15000)},
	)
	if _, err := api.SetPoolLeftover(t.Context(), true); err != nil {
		t.Fatal(err)
	}
	s := open(t, app, api, "/budgets?month=2026-02&open=close")
	s.WaitFor("three-way breakdown in Finish February 2026", has(s,
		"The budgets that carry over keep $60.",
		"$90 goes to the shared overflow pool.",
		"The rest is added to the income of the next month.",
	))
}

func TestMoveMoneyPoolPlusSupplementFromOthers(t *testing.T) {
	app, api := poolHousehold(t)
	kerneltest.Seed(t, app.Fixture, kernel.Budgets,
		domain.Budget{
			ID: "hobby", Name: "Hobby", CategoryID: "hobby", OwnerID: budgets.Shared,
			Period: domain.PeriodMonthly, Limit: usd(20000),
			RolloverMode: domain.RolloverPool, EffectiveFrom: date(time.February, 1), RolloverStart: date(time.February, 1),
		},
		domain.Budget{
			ID: "dining", Name: "Dining", CategoryID: "dining", OwnerID: budgets.Shared,
			Period: domain.PeriodMonthly, Limit: usd(10000),
			RolloverMode: domain.RolloverReset, EffectiveFrom: date(time.February, 1),
		},
		domain.Budget{
			ID: "travel", Name: "Travel", CategoryID: "travel", OwnerID: budgets.Shared,
			Period: domain.PeriodMonthly, Limit: usd(10000),
			RolloverMode: domain.RolloverReset, EffectiveFrom: date(time.February, 1),
		},
	)
	kerneltest.Seed(t, app.Fixture, kernel.Transactions,
		domain.Transaction{ID: "hobby-feb", Date: date(time.February, 10), CategoryID: "hobby", AccountID: "checking", Amount: usd(-16000)},
		domain.Transaction{ID: "dining-feb", Date: date(time.February, 10), CategoryID: "dining", AccountID: "checking", Amount: usd(-10000)},
		domain.Transaction{ID: "travel-feb", Date: date(time.February, 10), CategoryID: "travel", AccountID: "checking", Amount: usd(-10000)},
		domain.Transaction{ID: "dining-mar", Date: date(time.March, 8), CategoryID: "dining", AccountID: "checking", Amount: usd(-16000)},
	)

	s := open(t, app, api, "/budgets?month=2026-03&cover=dining")
	s.WaitFor("pool-only shows $20 still missing", has(s,
		"$40 comes from the shared overflow pool, using all of it.",
		"$40 can move now. $20 is still missing.",
	))
	s.Press("switch", "Also use other budgets if the pool is not enough")
	s.WaitFor("donor checklist appears", has(s,
		"Budgets that give",
		"Hobby",
		"Travel",
		"Move $60",
	))
	s.Press("checkbox", "Hobby")
	s.Press("checkbox", "Travel")
	s.WaitFor("Travel covers remaining $20", has(s,
		"Travel gives $20 and keeps $80.",
		"Move $60",
	))
	inDrawer(s, "Move $60")
	s.WaitFor("move completes", has(s, "Money moved"))
}

func barBaseRatio(t *testing.T, s *webuitest.Screen, barID string) float64 {
	t.Helper()
	parsePct := func(val string) float64 {
		num, err := strconv.ParseFloat(strings.TrimSuffix(val, "%"), 64)
		if err != nil || !strings.HasSuffix(val, "%") {
			t.Fatalf("expected percentage CSS var for %s, got %q (err=%v)", barID, val, err)
		}
		return num
	}
	lanes := s.QueryAll(`[data-bar="` + barID + `"] [data-lane]`)
	if len(lanes) != 1 {
		t.Fatalf("expected 1 lane for %s, got %d", barID, len(lanes))
	}
	baseVar, ok := lanes[0].CSSVar("--base")
	if !ok {
		t.Fatalf("missing --base CSS custom property on %s lane", barID)
	}
	limitVar, ok := lanes[0].CSSVar("--limit")
	if !ok {
		t.Fatalf("missing --limit CSS custom property on %s lane", barID)
	}
	return parsePct(baseVar) / parsePct(limitVar)
}

func TestPaceBarShadesOnlyPoolCushionNotUnfundedRaise(t *testing.T) {
	app, api := poolHousehold(t)
	kerneltest.Seed(t, app.Fixture, kernel.Budgets,
		domain.Budget{
			ID: "hobby", Name: "Hobby", CategoryID: "hobby", OwnerID: budgets.Shared,
			Period: domain.PeriodMonthly, Limit: usd(20000),
			RolloverMode: domain.RolloverPool, EffectiveFrom: date(time.February, 1), RolloverStart: date(time.February, 1),
		},
		domain.Budget{
			ID: "dining", Name: "Dining", CategoryID: "dining", OwnerID: budgets.Shared,
			Period: domain.PeriodMonthly, Limit: usd(10000),
			RolloverMode: domain.RolloverReset, EffectiveFrom: date(time.February, 1),
		},
	)
	kerneltest.Seed(t, app.Fixture, kernel.Transactions,
		domain.Transaction{ID: "hobby-feb", Date: date(time.February, 10), CategoryID: "hobby", AccountID: "checking", Amount: usd(-10000)},
		domain.Transaction{ID: "dining-feb", Date: date(time.February, 10), CategoryID: "dining", AccountID: "checking", Amount: usd(-10000)},
	)
	offer, err := api.CoverOffer(t.Context(), budgets.CoverAsk{
		Day: date(time.March, 15), To: map[string]money.Money{"dining": usd(1000)}, PoolOnly: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	page, err := api.Page(t.Context(), budgets.View{From: date(time.March, 1), To: date(time.March, 31)})
	if err != nil {
		t.Fatal(err)
	}
	var diningStamp kernel.Stamp
	for _, l := range page.Budgets {
		if l.ID == "dining" {
			diningStamp = l.Stamp
		}
	}
	if _, err := api.Cover(t.Context(), budgets.Cover{
		Day: date(time.March, 15), PoolStamps: offer.PoolStamps,
		Moves: []budgets.Move{{ToID: "dining", Stamp: diningStamp, FromPool: usd(1000)}},
	}); err != nil {
		t.Fatal(err)
	}
	page, err = api.Page(t.Context(), budgets.View{From: date(time.March, 1), To: date(time.March, 31)})
	if err != nil {
		t.Fatal(err)
	}
	for _, l := range page.Budgets {
		if l.ID == "dining" {
			diningStamp = l.Stamp
		}
	}
	if _, err := api.Raise(t.Context(), budgets.Raise{
		ID: "dining", Stamp: diningStamp, Day: date(time.March, 15), Amount: usd(9000),
	}); err != nil {
		t.Fatal(err)
	}

	s := open(t, app, api, "/budgets?month=2026-03")
	s.WaitFor("dining cushion note", has(s, "The shaded part before the limit is carried over or covered from the shared overflow pool."))
	if ratio := barBaseRatio(t, s, "dining"); ratio < 0.949 || ratio > 0.951 {
		t.Errorf("dining --base/--limit = %.4f, want 0.9500 ($190/$200, not $100/$200)", ratio)
	}
	detail := open(t, app, api, "/budgets?month=2026-03&open=dining")
	detail.WaitFor("pool draw and unfunded raise lines", has(detail,
		"From shared overflow pool", "$10.00",
		"Added this period", "$90.00",
	))
}

func TestPoolCardHidesCoverOverForShortForBillsOnly(t *testing.T) {
	app, api := poolHousehold(t)
	kerneltest.Seed(t, app.Fixture, kernel.Budgets,
		domain.Budget{
			ID: "hobby", Name: "Hobby", CategoryID: "hobby", OwnerID: budgets.Shared,
			Period: domain.PeriodMonthly, Limit: usd(20000),
			RolloverMode: domain.RolloverPool, EffectiveFrom: date(time.February, 1), RolloverStart: date(time.February, 1),
		},
		domain.Budget{
			ID: "dining", Name: "Dining", CategoryID: "dining", OwnerID: budgets.Shared,
			Period: domain.PeriodMonthly, Limit: usd(10000),
			RolloverMode: domain.RolloverReset, EffectiveFrom: date(time.February, 1),
		},
	)
	kerneltest.Seed(t, app.Fixture, kernel.Transactions,
		domain.Transaction{ID: "hobby-feb", Date: date(time.February, 10), CategoryID: "hobby", AccountID: "checking", Amount: usd(-10000)},
		domain.Transaction{ID: "dining-feb", Date: date(time.February, 10), CategoryID: "dining", AccountID: "checking", Amount: usd(-10000)},
	)
	kerneltest.Seed(t, app.Fixture, kernel.Recurring, domain.Recurring{
		ID: "bill", Label: "Dinner Bill", Amount: usd(-12000), Cadence: domain.CadenceMonthly,
		NextDue: date(time.March, 25), CategoryID: "dining", AccountID: "checking", CreatedAt: date(time.January, 1),
	})

	s := open(t, app, api, "/budgets?month=2026-03")
	s.WaitFor("pool balance without cover overspent button", has(s, "Shared overflow pool", "$100.00"))
	if strings.Contains(s.Text(), "Cover overspent") || len(s.QueryAll("#cover-over-USD")) != 0 {
		t.Errorf("expected no Cover overspent button when only ShortForBills exists:\n%s", s.Text())
	}
}

func TestPoolRecentDrawLinksToCoveredPeriodAndSkipsRemoved(t *testing.T) {
	app, api := poolHousehold(t)
	kerneltest.Seed(t, app.Fixture, kernel.Budgets,
		domain.Budget{
			ID: "hobby", Name: "Hobby", CategoryID: "hobby", OwnerID: budgets.Shared,
			Period: domain.PeriodMonthly, Limit: usd(20000),
			RolloverMode: domain.RolloverPool, EffectiveFrom: date(time.January, 1), RolloverStart: date(time.January, 1),
		},
		domain.Budget{
			ID: "dining", Name: "Dining", CategoryID: "dining", OwnerID: budgets.Shared,
			Period: domain.PeriodMonthly, Limit: usd(10000),
			RolloverMode: domain.RolloverReset, EffectiveFrom: date(time.January, 1),
		},
	)
	kerneltest.Seed(t, app.Fixture, kernel.Transactions,
		domain.Transaction{ID: "pay-jan", Date: date(time.January, 2), CategoryID: "salary", AccountID: "checking", Amount: usd(400000)},
		domain.Transaction{ID: "hobby-jan", Date: date(time.January, 10), CategoryID: "hobby", AccountID: "checking", Amount: usd(-10000)},
		domain.Transaction{ID: "dining-jan", Date: date(time.January, 10), CategoryID: "dining", AccountID: "checking", Amount: usd(-10000)},
		domain.Transaction{ID: "dining-feb", Date: date(time.February, 10), CategoryID: "dining", AccountID: "checking", Amount: usd(-12000)},
	)
	offer, err := api.CoverOffer(t.Context(), budgets.CoverAsk{
		Day: date(time.February, 15), To: map[string]money.Money{"dining": usd(2000)}, PoolOnly: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := api.Cover(t.Context(), budgets.Cover{
		Day: date(time.February, 15), Moves: offer.Moves, PoolStamps: offer.PoolStamps,
	}); err != nil {
		t.Fatal(err)
	}
	// Append an orphaned draw for a permanently removed budget alongside the live February draw.
	if _, err := app.Kernel.Do(t.Context(), kernel.Command{
		Name: "test.orphanDraw", Needs: kernel.EditRecords,
		Plan: func(tx *kernel.Tx) error {
			raw, _, err := kernel.Value(tx, kernel.Values, "cashflux:budgets:overflow-pool:USD")
			if err != nil {
				return err
			}
			var ledger domain.OverflowPoolLedger
			if err := json.Unmarshal([]byte(raw), &ledger); err != nil {
				return err
			}
			ledger.Draws = append(ledger.Draws, domain.OverflowDraw{
				ID: "orphan", BudgetID: "gone", BudgetName: "Gone",
				PeriodStart: "2026-03-01", At: date(time.March, 15), AmountMinor: 100,
			})
			out, err := json.Marshal(ledger)
			if err != nil {
				return err
			}
			return kernel.SetValue(tx, kernel.Values, "cashflux:budgets:overflow-pool:USD", string(out))
		},
	}); err != nil {
		t.Fatal(err)
	}

	s := open(t, app, api, "/budgets?month=2026-03")
	s.WaitFor("recent pool draws for dining and gone", has(s, "Shared overflow pool", "Dining", "Gone"))
	if n := len(s.QueryAll(`a[href="/budgets?day=2026-02-01&month=2026-02&open=dining"]`)); n != 1 {
		t.Errorf("expected 1 link to /budgets?day=2026-02-01&month=2026-02&open=dining, got %d", n)
	}
	for _, a := range s.QueryAll("a") {
		href, _ := a.Attr("href")
		if strings.Contains(href, "open=gone") || strings.Contains(a.Text(), "Gone") {
			t.Errorf("removed budget draw must not render a link, got text=%q href=%q", a.Text(), href)
		}
	}
}

func TestPoolWeeklyDrawLinkOpensExactWeek(t *testing.T) {
	app, api := poolHousehold(t)
	app.Clock.Set(date(time.March, 20))
	kerneltest.Seed(t, app.Fixture, kernel.Budgets,
		domain.Budget{
			ID: "hobby", Name: "Hobby", CategoryID: "hobby", OwnerID: budgets.Shared,
			Period: domain.PeriodMonthly, Limit: usd(20000),
			RolloverMode: domain.RolloverPool, EffectiveFrom: date(time.February, 1), RolloverStart: date(time.February, 1),
		},
		domain.Budget{
			ID: "dining", Name: "Dining", CategoryID: "dining", OwnerID: budgets.Shared,
			Period: domain.PeriodWeekly, Limit: usd(10000),
			RolloverMode: domain.RolloverReset, EffectiveFrom: date(time.February, 1),
		},
	)
	kerneltest.Seed(t, app.Fixture, kernel.Transactions,
		domain.Transaction{ID: "hobby-feb", Date: date(time.February, 10), CategoryID: "hobby", AccountID: "checking", Amount: usd(-10000)},
		domain.Transaction{ID: "dining-wk2", Date: date(time.March, 10), CategoryID: "dining", AccountID: "checking", Amount: usd(-14000)},
	)
	offer, err := api.CoverOffer(t.Context(), budgets.CoverAsk{
		Day: date(time.March, 10), To: map[string]money.Money{"dining": usd(4000)}, PoolOnly: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := api.Cover(t.Context(), budgets.Cover{
		Day: date(time.March, 10), Moves: offer.Moves, PoolStamps: offer.PoolStamps,
	}); err != nil {
		t.Fatal(err)
	}

	s := open(t, app, api, "/budgets?month=2026-03")
	s.WaitFor("recent weekly pool draw", has(s, "Shared overflow pool", "Dining"))
	const wantHref = "/budgets?day=2026-03-08&month=2026-03&open=dining"
	if n := len(s.QueryAll(`a[href="` + wantHref + `"]`)); n != 1 {
		t.Errorf("expected 1 link to %s, got %d", wantHref, n)
	}
	wk2 := open(t, app, api, wantHref)
	wk2.WaitFor("Week 2 pool covered line in drawer", has(wk2, "From shared overflow pool", "$40.00"))
	wk3 := open(t, app, api, "/budgets?month=2026-03&open=dining")
	wk3.WaitFor("Week 3 drawer without pool draw", has(wk3, "Dining", "$100.00"))
	if strings.Contains(wk3.Text(), "From shared overflow pool") {
		t.Errorf("Week 3 drawer should not show Week 2 pool draw:\n%s", wk3.Text())
	}
}
