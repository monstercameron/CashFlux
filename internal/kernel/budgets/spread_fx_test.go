// SPDX-License-Identifier: MIT

package budgets_test

import (
	"reflect"
	"testing"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/budgets"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/settings"
)

func TestSpreadSavingsNeverExceedsAskedAcrossFX(t *testing.T) {
	f := kerneltest.New(t)
	if _, err := f.Do(t.Context(), kernel.Command{Name: "test.fx", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
		return kernel.PutSettings(tx, settings.Settings{
			BaseCurrency:      "USD",
			BudgetMethodology: string(budgets.ZeroBased),
			FXRates:           currency.Quotes(map[string]float64{"EUR": 1.13}),
		})
	}}); err != nil {
		t.Fatal(err)
	}
	api := budgets.New(f.Kernel)
	if _, err := api.SetIncome(t.Context(), budgets.Income{Kind: budgets.FixedIncome, Fixed: usd(1000)}); err != nil {
		t.Fatal(err)
	}
	kerneltest.Seed(t, f, kernel.Accounts,
		domain.Account{ID: "e1", Name: "Euro 1", Type: domain.TypeSavings, Class: domain.ClassAsset, Currency: "EUR", OwnerID: budgets.Shared},
		domain.Account{ID: "e2", Name: "Euro 2", Type: domain.TypeSavings, Class: domain.ClassAsset, Currency: "EUR", OwnerID: budgets.Shared},
		domain.Account{ID: "e3", Name: "Euro 3", Type: domain.TypeSavings, Class: domain.ClassAsset, Currency: "EUR", OwnerID: budgets.Shared},
	)
	beforeDump := f.Store.Dump()
	rec, err := api.SpreadSavings(t.Context(), budgets.Spread{
		Amount: usd(1000),
		Accounts: []budgets.MonthlySavings{
			{AccountID: "e1", Amount: money.Zero("EUR")},
			{AccountID: "e2", Amount: money.Zero("EUR")},
			{AccountID: "e3", Amount: money.Zero("EUR")},
		},
	})
	if err != nil {
		t.Fatalf("SpreadSavings: %v", err)
	}
	if len(rec.Notices) != 0 {
		t.Fatalf("unexpected notices: %+v", rec.Notices)
	}
	var totalEUR int64
	for _, a := range kerneltest.All(t, f, kernel.Accounts) {
		totalEUR += a.MonthlySavings.Amount
	}
	if totalEUR != 883 {
		t.Fatalf("totalEUR = %d, want 883 (295+294+294)", totalEUR)
	}
	rates := currency.Rates{Base: "USD", Rates: currency.Quotes(map[string]float64{"EUR": 1.13})}
	worthUSD, err := rates.Convert(money.New(totalEUR, "EUR"), "USD")
	if err != nil {
		t.Fatal(err)
	}
	if worthUSD.Amount > 1000 {
		t.Fatalf("added %d EUR cents worth %d USD cents, exceeds asked 1000 USD cents", totalEUR, worthUSD.Amount)
	}
	p := page(t, api, budgets.View{})
	if p.Unassigned == nil || p.Unassigned.IsNegative() {
		t.Fatalf("Unassigned went negative after SpreadSavings: %v", p.Unassigned)
	}
	if _, err := f.Undo(t.Context(), rec); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(beforeDump, f.Store.Dump()) {
		t.Fatal("Undo did not restore exact store state")
	}
}

func TestSpreadSavingsRefusesOrNotifiesZeroConvertedShare(t *testing.T) {
	for _, rate := range []float64{150, 250} {
		f := kerneltest.New(t)
		if _, err := f.Do(t.Context(), kernel.Command{Name: "test.jpy", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
			return kernel.PutSettings(tx, settings.Settings{
				BaseCurrency: "JPY",
				FXRates:      currency.Quotes(map[string]float64{"USD": rate}),
			})
		}}); err != nil {
			t.Fatal(err)
		}
		kerneltest.Seed(t, f, kernel.Accounts,
			domain.Account{ID: "u1", Name: "US Savings", Type: domain.TypeSavings, Class: domain.ClassAsset, Currency: "USD", OwnerID: budgets.Shared},
		)
		beforeDump := f.Store.Dump()
		api := budgets.New(f.Kernel)
		_, err := api.SpreadSavings(t.Context(), budgets.Spread{
			Amount:   money.New(1, "JPY"),
			Accounts: []budgets.MonthlySavings{{AccountID: "u1", Amount: money.Zero("USD")}},
		})
		if !reflect.DeepEqual(codes(err), []string{budgets.ProblemTooSmall}) {
			t.Fatalf("rate=%v: got %v, want %s", rate, err, budgets.ProblemTooSmall)
		}
		if !reflect.DeepEqual(beforeDump, f.Store.Dump()) {
			t.Fatalf("rate=%v: refused SpreadSavings mutated store", rate)
		}
	}

	// Mixed JPY + USD with 2 JPY: USD share (1 JPY) converts to $0.00 -> left out with NoticeTooSmall, JPY gets all 2 JPY.
	f := kerneltest.New(t)
	if _, err := f.Do(t.Context(), kernel.Command{Name: "test.jpy", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
		return kernel.PutSettings(tx, settings.Settings{
			BaseCurrency: "JPY",
			FXRates:      currency.Quotes(map[string]float64{"USD": 150}),
		})
	}}); err != nil {
		t.Fatal(err)
	}
	kerneltest.Seed(t, f, kernel.Accounts,
		domain.Account{ID: "j1", Name: "Japan Savings", Type: domain.TypeSavings, Class: domain.ClassAsset, Currency: "JPY", OwnerID: budgets.Shared},
		domain.Account{ID: "u1", Name: "US Savings", Type: domain.TypeSavings, Class: domain.ClassAsset, Currency: "USD", OwnerID: budgets.Shared},
	)
	api := budgets.New(f.Kernel)
	rec, err := api.SpreadSavings(t.Context(), budgets.Spread{
		Amount: money.New(2, "JPY"),
		Accounts: []budgets.MonthlySavings{
			{AccountID: "j1", Amount: money.Zero("JPY")},
			{AccountID: "u1", Amount: money.Zero("USD")},
		},
	})
	if err != nil {
		t.Fatalf("mixed spread: %v", err)
	}
	if len(rec.Notices) != 1 || rec.Notices[0].Code != budgets.NoticeTooSmall {
		t.Fatalf("notices = %+v, want 1 NoticeTooSmall", rec.Notices)
	}
	got := map[string]int64{}
	for _, a := range kerneltest.All(t, f, kernel.Accounts) {
		got[a.ID] = a.MonthlySavings.Amount
	}
	if got["j1"] != 2 || got["u1"] != 0 {
		t.Fatalf("accounts = %v, want j1=2 u1=0", got)
	}
	if _, err := f.Undo(t.Context(), rec); err != nil {
		t.Fatal(err)
	}
}
