// SPDX-License-Identifier: MIT

package apphost

import (
	"io"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/appstate"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel/dashboard"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/store"
)

func TestHomeComingAfterAndGoalDeductionsPassRatesForCrossCurrencyDebtBills(t *testing.T) {
	rate, err := money.ParseRate("1.10")
	if err != nil {
		t.Fatal(err)
	}
	apr := 6.0

	t.Run("coming_after_includes_foreign_loan_with_small_usd_extra_bill", func(t *testing.T) {
		now := time.Date(2026, 3, 28, 12, 0, 0, 0, time.UTC)
		app, err := appstate.New(io.Discard, false)
		if err != nil {
			t.Fatal(err)
		}
		app.SetClock(func() time.Time { return now })
		if err := app.Store().Load(store.Dataset{
			Settings: store.Settings{
				BaseCurrency: "USD",
				FXRates:      map[string]money.Rate{"EUR": rate},
			},
			Accounts: []domain.Account{
				{ID: "chk", Name: "Checking", Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "USD", OpeningBalance: money.New(10_000_00, "USD")},
				{ID: "eur-loan", Name: "Euro Loan", Class: domain.ClassLiability, Type: domain.TypeLoan, Currency: "EUR",
					OpeningBalance: money.New(-5_000_00, "EUR"), InterestRateAPR: &apr, MinPayment: money.New(500_00, "EUR"), DueDayOfMonth: 3},
			},
			Recurring: []domain.Recurring{
				{ID: "r-small", Label: "Small Euro Extra", Amount: money.New(-50_00, "USD"), Cadence: domain.CadenceMonthly,
					NextDue: time.Date(2026, 4, 3, 0, 0, 0, 0, time.UTC), AccountID: "chk", PaysAccountID: "eur-loan",
					CreatedAt: time.Date(2026, 3, 1, 0, 0, 0, 0, time.UTC)},
			},
		}); err != nil {
			t.Fatal(err)
		}
		h, err := New(app, Options{})
		if err != nil {
			t.Fatal(err)
		}
		hp, err := h.Dashboard.Page(t.Context(), dashboard.View{})
		if err != nil {
			t.Fatal(err)
		}
		if hp.Spendable.After == nil || hp.Spendable.After.Count != 2 || hp.Spendable.After.Total.Amount.Amount != 600_00 {
			t.Errorf("Home.Spendable.After dropped EUR loan bill: got %+v (want Count=2, Total=$600.00)", hp.Spendable.After)
		}
	})

	t.Run("saving_book_owed_uses_rates_so_debt_goal_sees_eur_minimum_and_usd_extra", func(t *testing.T) {
		now := time.Date(2026, 3, 10, 12, 0, 0, 0, time.UTC)
		app, err := appstate.New(io.Discard, false)
		if err != nil {
			t.Fatal(err)
		}
		app.SetClock(func() time.Time { return now })
		if err := app.Store().Load(store.Dataset{
			Settings: store.Settings{
				BaseCurrency: "USD",
				FXRates:      map[string]money.Rate{"EUR": rate},
			},
			Accounts: []domain.Account{
				{ID: "chk", Name: "Checking", Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "USD", OpeningBalance: money.New(10_000_00, "USD")},
				{ID: "eur-loan", Name: "Euro Loan", Class: domain.ClassLiability, Type: domain.TypeLoan, Currency: "EUR",
					OpeningBalance: money.New(-5_000_00, "EUR"), InterestRateAPR: &apr, MinPayment: money.New(500_00, "EUR"), DueDayOfMonth: 15},
			},
			Recurring: []domain.Recurring{
				{ID: "r-small", Label: "Small Euro Extra", Amount: money.New(-50_00, "USD"), Cadence: domain.CadenceMonthly,
					NextDue: time.Date(2026, 3, 15, 0, 0, 0, 0, time.UTC), AccountID: "chk", PaysAccountID: "eur-loan",
					CreatedAt: time.Date(2026, 3, 1, 0, 0, 0, 0, time.UTC)},
			},
			Goals: []domain.Goal{
				{ID: "g-eur", Name: "Pay off Euro Loan", AccountID: "eur-loan", TargetAmount: money.New(5_500_00, "USD"),
					MonthlyContribution: money.New(600_00, "USD"), CreatedAt: time.Date(2026, 3, 1, 0, 0, 0, 0, time.UTC)},
			},
		}); err != nil {
			t.Fatal(err)
		}
		h, err := New(app, Options{})
		if err != nil {
			t.Fatal(err)
		}
		hp, err := h.Dashboard.Page(t.Context(), dashboard.View{})
		if err != nil {
			t.Fatal(err)
		}
		// EUR 500 ($550) + USD 50 = $600 in bills covers the $600/mo debt goal completely -> Goals=$0, Left=$9,400.
		if hp.Spendable.Bills.Amount.Amount != 600_00 || hp.Spendable.Goals.Amount.Amount != 0 || hp.Spendable.Left.Amount.Amount != 9_400_00 {
			t.Errorf("debt goal missed EUR minimum bill because saving.Book omitted Rates: Bills=%v Goals=%v Left=%v (want Bills=$600, Goals=$0, Left=$9,400)",
				hp.Spendable.Bills.Amount, hp.Spendable.Goals.Amount, hp.Spendable.Left.Amount)
		}
	})
}
