// SPDX-License-Identifier: MIT

package apphost

import (
	"io"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/appstate"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/allocation"
	"github.com/monstercameron/CashFlux/internal/kernel/dashboard"
	"github.com/monstercameron/CashFlux/internal/kernel/recurring"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/store"
)

func TestArchivedDebtBillWaitsAndGoalAsksNothingThenResumes(t *testing.T) {
	t.Run("bill_waits_never_books_plain_expense_and_returns_on_unarchive", func(t *testing.T) {
		now := time.Date(2026, 3, 15, 12, 0, 0, 0, time.UTC)
		apr := 6.0
		app, err := appstate.New(io.Discard, false)
		if err != nil {
			t.Fatal(err)
		}
		app.SetClock(func() time.Time { return now })
		if err := app.Store().Load(store.Dataset{
			Settings: store.Settings{BaseCurrency: "USD"},
			Accounts: []domain.Account{
				{ID: "chk", Name: "Checking", Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "USD", OpeningBalance: money.New(5_000_00, "USD")},
				{ID: "loan", Name: "Old Loan", Class: domain.ClassLiability, Type: domain.TypeLoan, Currency: "USD",
					OpeningBalance: money.New(-1_000_00, "USD"), InterestRateAPR: &apr, MinPayment: money.New(500_00, "USD"), DueDayOfMonth: 15},
			},
			Recurring: []domain.Recurring{
				{ID: "bill-loan", Label: "Old Loan", Amount: money.New(-500_00, "USD"), Cadence: domain.CadenceMonthly,
					NextDue: time.Date(2026, 3, 15, 0, 0, 0, 0, time.UTC), AccountID: "chk", PaysAccountID: "loan", Autopost: true,
					CreatedAt: time.Date(2026, 3, 1, 0, 0, 0, 0, time.UTC)},
			},
		}); err != nil {
			t.Fatal(err)
		}
		h, err := New(app, Options{})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := h.Accounts.SetArchived(t.Context(), "loan", true); err != nil {
			t.Fatal(err)
		}
		posted, err := h.Recurring.PostDue(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		if posted.Count != 0 {
			t.Fatalf("PostDue booked %d entries while linked debt was archived", posted.Count)
		}
		if _, err := h.Recurring.Pay(t.Context(), recurring.Payment{
			ID: "bill-loan", Due: time.Date(2026, 3, 15, 0, 0, 0, 0, time.UTC), On: now,
		}); err == nil {
			t.Fatalf("Recurring.Pay succeeded for a bill paying an archived debt")
		}
		txns, err := kernel.Query(t.Context(), h.Kernel, func(r kernel.Reader) ([]domain.Transaction, error) {
			return kernel.List(r, kernel.Transactions)
		})
		if err != nil {
			t.Fatal(err)
		}
		if len(txns) != 0 {
			t.Fatalf("expected 0 transactions while debt archived, got %d", len(txns))
		}
		hp, err := h.Dashboard.Page(t.Context(), dashboard.View{})
		if err != nil {
			t.Fatal(err)
		}
		if hp.Spendable.Bills.Amount.Amount != 0 || hp.Spendable.Left.Amount.Amount != 5_000_00 {
			t.Errorf("archived debt bill still deducted from Spendable: Bills=%v Left=%v", hp.Spendable.Bills.Amount, hp.Spendable.Left.Amount)
		}
		rp, err := h.Recurring.Page(t.Context(), recurring.View{})
		if err != nil {
			t.Fatal(err)
		}
		if rp.Out.Month.Amount.Amount != 0 {
			t.Errorf("archived debt bill still counted in Recurring.Out.Month=%v", rp.Out.Month.Amount)
		}

		// Unarchiving brings the bill back and posts it as a transfer to the debt.
		if _, err := h.Accounts.SetArchived(t.Context(), "loan", false); err != nil {
			t.Fatal(err)
		}
		posted, err = h.Recurring.PostDue(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		if posted.Count != 1 {
			t.Fatalf("after unarchiving debt, PostDue booked %d, want 1", posted.Count)
		}
		txns, err = kernel.Query(t.Context(), h.Kernel, func(r kernel.Reader) ([]domain.Transaction, error) {
			return kernel.List(r, kernel.Transactions)
		})
		if err != nil {
			t.Fatal(err)
		}
		hasTransfer := false
		for _, tx := range txns {
			if tx.AccountID == "chk" && tx.TransferAccountID == "loan" {
				hasTransfer = true
			}
			if tx.AccountID == "chk" && tx.TransferAccountID == "" {
				t.Errorf("unarchived bill booked plain expense instead of transfer: %+v", tx)
			}
		}
		if !hasTransfer {
			t.Errorf("expected transfer to loan after unarchiving, got %+v", txns)
		}
	})

	t.Run("goal_asks_nothing_while_archived_and_returns_on_unarchive", func(t *testing.T) {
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
				{ID: "loan", Name: "Old Loan", Class: domain.ClassLiability, Type: domain.TypeLoan, Currency: "USD", OpeningBalance: money.New(-5_000_00, "USD")},
			},
			Goals: []domain.Goal{
				{ID: "g-loan", Name: "Pay off Old Loan", AccountID: "loan", TargetAmount: money.New(5_000_00, "USD"),
					TargetDate: time.Date(2026, 7, 31, 0, 0, 0, 0, time.UTC), CreatedAt: time.Date(2026, 3, 1, 0, 0, 0, 0, time.UTC)},
			},
		}); err != nil {
			t.Fatal(err)
		}
		h, err := New(app, Options{})
		if err != nil {
			t.Fatal(err)
		}
		before, err := h.Dashboard.Page(t.Context(), dashboard.View{})
		if err != nil {
			t.Fatal(err)
		}
		if before.Spendable.Goals.Amount.Amount <= 0 {
			t.Fatalf("expected active debt goal to ask for money before archiving, got %v", before.Spendable.Goals.Amount)
		}
		if _, err := h.Accounts.SetArchived(t.Context(), "loan", true); err != nil {
			t.Fatal(err)
		}
		hp, err := h.Dashboard.Page(t.Context(), dashboard.View{})
		if err != nil {
			t.Fatal(err)
		}
		al, err := h.Allocation.Plan(t.Context(), allocation.Ask{})
		if err != nil {
			t.Fatal(err)
		}
		if hp.Spendable.Goals.Amount.Amount != 0 || hp.Spendable.Left.Amount.Amount != 5_000_00 || len(al.Places) != 0 {
			t.Errorf("archived debt goal still cut Spendable: Goals=%v Left=%v AllocatePlaces=%d",
				hp.Spendable.Goals.Amount, hp.Spendable.Left.Amount, len(al.Places))
		}
		if _, err := h.Accounts.SetArchived(t.Context(), "loan", false); err != nil {
			t.Fatal(err)
		}
		restored, err := h.Dashboard.Page(t.Context(), dashboard.View{})
		if err != nil {
			t.Fatal(err)
		}
		if restored.Spendable.Goals.Amount != before.Spendable.Goals.Amount || restored.Spendable.Left.Amount != before.Spendable.Left.Amount {
			t.Errorf("unarchiving debt did not restore goal on Home: got Goals=%v Left=%v, want Goals=%v Left=%v",
				restored.Spendable.Goals.Amount, restored.Spendable.Left.Amount, before.Spendable.Goals.Amount, before.Spendable.Left.Amount)
		}
	})
}
