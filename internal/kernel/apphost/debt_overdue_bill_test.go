// SPDX-License-Identifier: MIT

package apphost

import (
	"io"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/appstate"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/dashboard"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/store"
)

func TestOverdueDebtBillDoesNotDoubleCountWithGoalAndWaitingTransfer(t *testing.T) {
	setup := func(t *testing.T, now *time.Time, gls []domain.Goal) *Host {
		t.Helper()
		app, err := appstate.New(io.Discard, false)
		if err != nil {
			t.Fatal(err)
		}
		app.SetClock(func() time.Time { return *now })
		apr := 6.0
		if err := app.Store().Load(store.Dataset{
			Settings: store.Settings{BaseCurrency: "USD"},
			Accounts: []domain.Account{
				{ID: "chk", Name: "Checking", Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "USD", OpeningBalance: money.New(5_000_00, "USD")},
				{ID: "loan", Name: "Auto Loan", Class: domain.ClassLiability, Type: domain.TypeLoan, Currency: "USD",
					OpeningBalance: money.New(-5_000_00, "USD"), InterestRateAPR: &apr, MinPayment: money.New(500_00, "USD"), DueDayOfMonth: 10},
			},
			Recurring: []domain.Recurring{
				{ID: "bill-loan", Label: "Auto Loan", Amount: money.New(-500_00, "USD"), Cadence: domain.CadenceMonthly,
					NextDue: time.Date(2026, 3, 10, 0, 0, 0, 0, time.UTC), AccountID: "chk", PaysAccountID: "loan",
					CreatedAt: time.Date(2026, 3, 1, 0, 0, 0, 0, time.UTC)},
			},
			Goals: gls,
		}); err != nil {
			t.Fatal(err)
		}
		h, err := New(app, Options{})
		if err != nil {
			t.Fatal(err)
		}
		return h
	}

	t.Run("with_debt_goal", func(t *testing.T) {
		now := time.Date(2026, 3, 9, 12, 0, 0, 0, time.UTC)
		h := setup(t, &now, []domain.Goal{
			{ID: "g-loan", Name: "Pay off Auto Loan", AccountID: "loan", TargetAmount: money.New(5_000_00, "USD"),
				TargetDate: time.Date(2026, 12, 31, 0, 0, 0, 0, time.UTC), CreatedAt: time.Date(2026, 3, 1, 0, 0, 0, 0, time.UTC)},
		})
		hpBefore, err := h.Dashboard.Page(t.Context(), dashboard.View{})
		if err != nil {
			t.Fatal(err)
		}
		now = time.Date(2026, 3, 12, 12, 0, 0, 0, time.UTC)
		hpAfter, err := h.Dashboard.Page(t.Context(), dashboard.View{})
		if err != nil {
			t.Fatal(err)
		}
		if hpAfter.Spendable.Goals.Amount != hpBefore.Spendable.Goals.Amount || hpAfter.Spendable.Left.Amount != hpBefore.Spendable.Left.Amount {
			t.Errorf("overdue debt bill double-counted with debt goal: Mar 9=(Bills=%v Goals=%v Left=%v), Mar 12=(Late=%v Goals=%v Left=%v)",
				hpBefore.Spendable.Bills.Amount, hpBefore.Spendable.Goals.Amount, hpBefore.Spendable.Left.Amount,
				hpAfter.Spendable.Late.Amount, hpAfter.Spendable.Goals.Amount, hpAfter.Spendable.Left.Amount)
		}
	})

	t.Run("with_waiting_transfer", func(t *testing.T) {
		now := time.Date(2026, 3, 9, 12, 0, 0, 0, time.UTC)
		h := setup(t, &now, nil)
		if _, err := h.Kernel.Do(t.Context(), kernel.Command{Name: "test.earmark", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
			arr := money.New(500_00, "USD")
			return kernel.Put(tx, kernel.Earmarks, domain.Earmark{
				ID: "em-1", DestinationKind: domain.EarmarkKindDebt, DestinationID: "loan",
				FromID: "chk", Currency: "USD", Amount: money.New(500_00, "USD"), Arrives: &arr, CreatedAt: now,
			})
		}}); err != nil {
			t.Fatal(err)
		}
		hpBefore, err := h.Dashboard.Page(t.Context(), dashboard.View{})
		if err != nil {
			t.Fatal(err)
		}
		now = time.Date(2026, 3, 12, 12, 0, 0, 0, time.UTC)
		hpAfter, err := h.Dashboard.Page(t.Context(), dashboard.View{})
		if err != nil {
			t.Fatal(err)
		}
		if hpAfter.Spendable.Planned.Amount.Amount != 0 || hpAfter.Spendable.Left.Amount != hpBefore.Spendable.Left.Amount {
			t.Errorf("overdue debt bill double-counted with waiting transfer: Mar 9=(Bills=%v Planned=%v Left=%v), Mar 12=(Late=%v Planned=%v Left=%v)",
				hpBefore.Spendable.Bills.Amount, hpBefore.Spendable.Planned.Amount, hpBefore.Spendable.Left.Amount,
				hpAfter.Spendable.Late.Amount, hpAfter.Spendable.Planned.Amount, hpAfter.Spendable.Left.Amount)
		}
	})
}
