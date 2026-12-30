// SPDX-License-Identifier: MIT

package apphost

import (
	"io"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/appstate"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel/accounts"
	"github.com/monstercameron/CashFlux/internal/kernel/goals"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/store"
)

func TestSameDayPaymentCountsForDebtGoalAndExcludesEarlierSameDayPayment(t *testing.T) {
	t.Run("add_partial_debt_goal_counts_same_day_payment_after_creation_not_before", func(t *testing.T) {
		now := time.Date(2026, 3, 15, 12, 0, 0, 0, time.UTC)
		app, err := appstate.New(io.Discard, false)
		if err != nil {
			t.Fatal(err)
		}
		app.SetClock(func() time.Time { return now })
		if err := app.Store().Load(store.Dataset{
			Settings: store.Settings{BaseCurrency: "USD"},
			Accounts: []domain.Account{
				{ID: "chk", Name: "Checking", Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "USD", OpeningBalance: money.New(5_000_00, "USD")},
				{ID: "visa", Name: "Visa", Class: domain.ClassLiability, Type: domain.TypeCreditCard, Currency: "USD", OpeningBalance: money.New(-5_200_00, "USD")},
			},
		}); err != nil {
			t.Fatal(err)
		}
		h, err := New(app, Options{})
		if err != nil {
			t.Fatal(err)
		}
		// Payment made BEFORE creating the goal on the same day should not count.
		if _, err := h.Accounts.Transfer(t.Context(), accounts.Transfer{
			ID: "p-before", FromAccountID: "chk", ToAccountID: "visa", Amount: money.New(200_00, "USD"), Day: now,
		}); err != nil {
			t.Fatal(err)
		}
		tgt := money.New(1_000_00, "USD")
		if _, err := h.Goals.Add(t.Context(), goals.Draft{
			ID: "g-part", Name: "Pay down Visa", Measure: goals.Money, Currency: "USD", Target: &tgt, AccountID: "visa",
		}); err != nil {
			t.Fatal(err)
		}
		gp0, err := h.Goals.Goal(t.Context(), "g-part")
		if err != nil {
			t.Fatal(err)
		}
		if gp0.Have.Amount != 0 {
			t.Fatalf("right after creation, Have=%v, want $0.00", gp0.Have)
		}
		// Payment made AFTER creating the goal on the same day counts immediately and on later days.
		if _, err := h.Accounts.Transfer(t.Context(), accounts.Transfer{
			ID: "p-after", FromAccountID: "chk", ToAccountID: "visa", Amount: money.New(400_00, "USD"), Day: now,
		}); err != nil {
			t.Fatal(err)
		}
		gp1, err := h.Goals.Goal(t.Context(), "g-part")
		if err != nil {
			t.Fatal(err)
		}
		if gp1.Have.Amount != 400_00 {
			t.Errorf("same-day $400 payment gave Have=%v, want $400.00", gp1.Have)
		}
		now = time.Date(2026, 3, 20, 12, 0, 0, 0, time.UTC)
		gp2, err := h.Goals.Goal(t.Context(), "g-part")
		if err != nil {
			t.Fatal(err)
		}
		if gp2.Have.Amount != 400_00 {
			t.Errorf("5 days later Have=%v, want $400.00", gp2.Have)
		}
	})

	t.Run("answer_debt_yes_records_starting_owed_and_counts_same_day_payment", func(t *testing.T) {
		now := time.Date(2026, 3, 15, 12, 0, 0, 0, time.UTC)
		app, err := appstate.New(io.Discard, false)
		if err != nil {
			t.Fatal(err)
		}
		app.SetClock(func() time.Time { return now })
		if err := app.Store().Load(store.Dataset{
			Settings: store.Settings{BaseCurrency: "USD"},
			Accounts: []domain.Account{
				{ID: "chk", Name: "Checking", Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "USD", OpeningBalance: money.New(5_000_00, "USD")},
				{ID: "visa", Name: "Visa", Class: domain.ClassLiability, Type: domain.TypeCreditCard, Currency: "USD", OpeningBalance: money.New(-5_000_00, "USD")},
			},
			Goals: []domain.Goal{
				{ID: "g-ask", Name: "Pay down Visa", TargetAmount: money.New(1_000_00, "USD"), CurrentAmount: money.Zero("USD"),
					CreatedAt: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)},
			},
		}); err != nil {
			t.Fatal(err)
		}
		h, err := New(app, Options{})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := h.Goals.AnswerDebt(t.Context(), "g-ask", "visa", true); err != nil {
			t.Fatal(err)
		}
		if _, err := h.Accounts.Transfer(t.Context(), accounts.Transfer{
			ID: "p-same", FromAccountID: "chk", ToAccountID: "visa", Amount: money.New(350_00, "USD"), Day: now,
		}); err != nil {
			t.Fatal(err)
		}
		gp, err := h.Goals.Goal(t.Context(), "g-ask")
		if err != nil {
			t.Fatal(err)
		}
		if gp.Have.Amount != 350_00 {
			t.Errorf("AnswerDebt same-day payment gave Have=%v, want $350.00", gp.Have)
		}
	})
}
