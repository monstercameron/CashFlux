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
	"github.com/monstercameron/CashFlux/internal/webui/webuitest"
)

func TestHeadlineAndOverLimitWarningAreDistinct(t *testing.T) {
	app := webuitest.New(t)
	f := app.Fixture
	cat := func(id, name string) domain.Category {
		return domain.Category{ID: id, Name: name, Kind: domain.KindExpense, CategoryClass: domain.ClassFlex}
	}
	bud := func(id, name, catID string, limit int64) domain.Budget {
		return domain.Budget{ID: id, Name: name, CategoryID: catID, OwnerID: budgets.Shared, Period: domain.PeriodMonthly, Limit: usd(limit)}
	}
	kerneltest.Seed(t, f, kernel.Categories, cat("groceries", "Groceries"), cat("clothes", "Clothes"), cat("transit", "Transit"))
	kerneltest.Seed(t, f, kernel.Accounts, domain.Account{ID: "checking", Name: "Checking", Type: domain.TypeChecking, Currency: "USD", OwnerID: budgets.Shared})
	kerneltest.Seed(t, f, kernel.Budgets,
		bud("groceries", "Groceries", "groceries", 50000),
		bud("clothes", "Clothes", "clothes", 20000),
		bud("transit", "Transit", "transit", 30000),
	)
	// Groceries: $620 of $500 -> $120 over.
	// Clothes: $230 of $200 -> $30 over. Over-limit total = $150.
	// Transit: $220 of $300 -> $80 left. Overall across all budgets = $70 over.
	kerneltest.Seed(t, f, kernel.Transactions,
		domain.Transaction{ID: "t1", Date: date(time.March, 5), CategoryID: "groceries", AccountID: "checking", Amount: usd(-62000)},
		domain.Transaction{ID: "t2", Date: date(time.March, 6), CategoryID: "clothes", AccountID: "checking", Amount: usd(-23000)},
		domain.Transaction{ID: "t3", Date: date(time.March, 7), CategoryID: "transit", AccountID: "checking", Amount: usd(-22000)},
	)

	s := open(t, app, budgets.New(app.Kernel), "/budgets?month=2026-03")
	s.WaitFor("both overage phrases", has(s,
		"Across all budgets, you are $70 over for March 2026.",
		"2 over-limit budgets are $150 over in total.",
	))
	text := s.Text()
	for _, old := range []string{"All in all you are", "over together."} {
		if strings.Contains(text, old) {
			t.Errorf("still found ambiguous wording %q in:\n%s", old, text)
		}
	}
}

func TestCarriedDeficitShowsPlainStartNote(t *testing.T) {
	app := webuitest.New(t)
	f := app.Fixture
	kerneltest.Seed(t, f, kernel.Categories,
		domain.Category{ID: "dining", Name: "Dining", Kind: domain.KindExpense, CategoryClass: domain.ClassFlex},
		domain.Category{ID: "books", Name: "Books", Kind: domain.KindExpense, CategoryClass: domain.ClassFlex},
		domain.Category{ID: "music", Name: "Music", Kind: domain.KindExpense, CategoryClass: domain.ClassFlex},
	)
	kerneltest.Seed(t, f, kernel.Accounts, domain.Account{ID: "checking", Name: "Checking", Type: domain.TypeChecking, Currency: "USD", OwnerID: budgets.Shared})
	kerneltest.Seed(t, f, kernel.Budgets,
		// April: $500 base - $800 carried = -$300 effective limit.
		domain.Budget{ID: "dining", Name: "Dining", CategoryID: "dining", OwnerID: budgets.Shared, Period: domain.PeriodMonthly, Limit: usd(50000), Rollover: true, RolloverStart: date(time.March, 1)},
		// April: $500 base - $500 carried = $0 effective limit.
		domain.Budget{ID: "books", Name: "Books", CategoryID: "books", OwnerID: budgets.Shared, Period: domain.PeriodMonthly, Limit: usd(50000), Rollover: true, RolloverStart: date(time.March, 1)},
		// April: $500 base - $200 carried = $300 effective limit (positive).
		domain.Budget{ID: "music", Name: "Music", CategoryID: "music", OwnerID: budgets.Shared, Period: domain.PeriodMonthly, Limit: usd(50000), Rollover: true, RolloverStart: date(time.March, 1)},
	)
	kerneltest.Seed(t, f, kernel.Transactions,
		domain.Transaction{ID: "d1", Date: date(time.March, 10), CategoryID: "dining", AccountID: "checking", Amount: usd(-130000)},
		domain.Transaction{ID: "b1", Date: date(time.March, 11), CategoryID: "books", AccountID: "checking", Amount: usd(-100000)},
		domain.Transaction{ID: "m1", Date: date(time.March, 12), CategoryID: "music", AccountID: "checking", Amount: usd(-70000)},
	)

	s := open(t, app, budgets.New(app.Kernel), "/budgets?month=2026-04")
	s.WaitFor("carried deficit notes", has(s,
		"Already over at the start",
		"$500.00, less $800.00 over in March",
		"Nothing left at the start",
		"$500.00, less $500.00 over in March",
	))
	dining := s.QueryAll(`[data-bar="dining"]`)
	if len(dining) != 1 || !strings.Contains(dining[0].Text(), "Already over at the start") {
		t.Errorf("expected Dining bar to explain negative limit, got %d bars", len(dining))
	}
	books := s.QueryAll(`[data-bar="books"]`)
	if len(books) != 1 || !strings.Contains(books[0].Text(), "Nothing left at the start") {
		t.Errorf("expected Books bar to explain zero effective limit, got %d bars", len(books))
	}
	music := s.QueryAll(`[data-bar="music"]`)
	if len(music) != 1 {
		t.Fatalf("expected Music bar, got %d", len(music))
	}
	if got := music[0].Text(); strings.Contains(got, "Already over at the start") || strings.Contains(got, "Nothing left at the start") {
		t.Errorf("Music bar with positive effective limit should not show start-over note: %s", got)
	}
}

func TestMoveMoneyClarityNoSpareRoomAndDonorPreview(t *testing.T) {
	t.Run("no spare room distinguishes raise limit and states month", func(t *testing.T) {
		app, api := household(t)
		s := open(t, app, api, "/budgets?month=2026-02&cover=food")
		s.WaitFor("raise limit clarity", has(s,
			"How to cover it",
			"Move from other budgets",
			"No other budget has spare room in February 2026.",
			"Raise limit",
			"Adds room without taking from other budgets.",
			"Food may spend $38 more.",
			"Applies to February 2026.",
		))
		radio := s.Find("radio", "Move from other budgets")
		_, hasDisabled := radio.Attr("disabled")
		aria, _ := radio.Attr("aria-disabled")
		if !hasDisabled && aria != "true" {
			t.Errorf("expected 'Move from other budgets' radio to be disabled when no other budget has spare room")
		}
		s.Press("radio", "This period and every one after it")
		s.WaitFor("always month preview", has(s, "Applies to February 2026 and every period after it."))
	})

	t.Run("donor preview shows remaining balance and month", func(t *testing.T) {
		app := webuitest.New(t)
		f := app.Fixture
		kerneltest.Seed(t, f, kernel.Categories,
			domain.Category{ID: "food", Name: "Food", Kind: domain.KindExpense, CategoryClass: domain.ClassFlex},
			domain.Category{ID: "travel", Name: "Travel", Kind: domain.KindExpense, CategoryClass: domain.ClassFlex},
		)
		kerneltest.Seed(t, f, kernel.Accounts, domain.Account{ID: "checking", Name: "Checking", Type: domain.TypeChecking, Currency: "USD", OwnerID: budgets.Shared})
		kerneltest.Seed(t, f, kernel.Budgets,
			domain.Budget{ID: "food", Name: "Food", CategoryID: "food", OwnerID: budgets.Shared, Period: domain.PeriodMonthly, Limit: usd(40000)},
			domain.Budget{ID: "travel", Name: "Travel", CategoryID: "travel", OwnerID: budgets.Shared, Period: domain.PeriodMonthly, Limit: usd(50000)},
		)
		kerneltest.Seed(t, f, kernel.Transactions,
			domain.Transaction{ID: "f1", Date: date(time.February, 10), CategoryID: "food", AccountID: "checking", Amount: usd(-50000)},
		)
		s := open(t, app, budgets.New(app.Kernel), "/budgets?month=2026-02&cover=food")
		s.WaitFor("donor preview and month", has(s,
			"All covered. $100 moves now.",
			"Travel gives $100 and keeps $400.",
			"Applies to February 2026.",
		))
	})
}
