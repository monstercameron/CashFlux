// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package budgets_test

import (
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
