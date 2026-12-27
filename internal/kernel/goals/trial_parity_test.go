// SPDX-License-Identifier: MIT

package goals

import (
	"reflect"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/settings"
)

func TestTrialFastPathMatchesReferenceStop(t *testing.T) {
	f := kerneltest.New(t)
	today := f.Today()
	f.Store.Write(t, "settings", "app", settings.Settings{
		BaseCurrency: "USD",
		FXRates:      currency.Quotes(map[string]float64{"EUR": 1.25}),
	})
	kerneltest.Seed(t, f, kernel.Accounts,
		domain.Account{ID: "chk", Name: "Checking", Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "USD", OpeningBalance: money.New(500_000, "USD")},
		domain.Account{ID: "sav-eur", Name: "Euro Savings", Class: domain.ClassAsset, Type: domain.TypeSavings, Currency: "EUR", OpeningBalance: money.New(200_000, "EUR")},
		domain.Account{ID: "arch", Name: "Old", Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "USD", Archived: true},
		domain.Account{ID: "loan", Name: "Car Loan", Class: domain.ClassLiability, Type: domain.TypeLoan, Currency: "USD", OpeningBalance: money.New(-400_000, "USD")},
	)
	// Seed 4 months of regular income and spending so TypicalMonth is known and leaves ~$500/mo.
	for m := 1; m <= 4; m++ {
		d := time.Date(today.Year(), today.Month(), 15, 0, 0, 0, 0, time.UTC).AddDate(0, -m, 0)
		kerneltest.Seed(t, f, kernel.Transactions,
			domain.Transaction{ID: "inc-" + d.Format("200601"), AccountID: "chk", Date: d, Amount: money.New(300_000, "USD"), Source: domain.TxnSourceManual},
			domain.Transaction{ID: "exp-" + d.Format("200601"), AccountID: "chk", Date: d, Amount: money.New(-250_000, "USD"), Source: domain.TxnSourceManual},
		)
	}
	kerneltest.Seed(t, f, kernel.Transactions,
		domain.Transaction{ID: "fut", AccountID: "chk", Date: today.AddDate(0, 0, 10), Amount: money.New(-5_000, "USD"), Source: domain.TxnSourceManual},
		domain.Transaction{ID: "xfer-out", AccountID: "chk", TransferAccountID: "sav-eur", TransferGroupID: "g1", Date: today.AddDate(0, 0, -2), Amount: money.New(-10_000, "USD"), Source: domain.TxnSourceManual},
		domain.Transaction{ID: "xfer-in", AccountID: "sav-eur", TransferAccountID: "chk", TransferGroupID: "g1", Date: today.AddDate(0, 0, -2), Amount: money.New(8_000, "EUR"), Source: domain.TxnSourceManual},
	)
	kerneltest.Seed(t, f, kernel.Goals,
		domain.Goal{ID: "g-flat", Name: "Emergency", Kind: domain.GoalKindFinancial, FundingOrder: 1, TargetAmount: money.New(120_000, "USD"), CurrentAmount: money.New(20_000, "USD"), MonthlyContribution: money.New(20_000, "USD"), TargetDate: today.AddDate(0, 8, 0),
			Moves: []domain.GoalMove{{ID: "m1", Kind: domain.GoalMoveSpent, Day: time.Date(today.Year(), today.Month(), 2, 0, 0, 0, 0, time.UTC), Amount: money.New(2_000, "USD")}}},
		domain.Goal{ID: "g-grow", Name: "Retire", Kind: domain.GoalKindFinancial, FundingOrder: 2, TargetAmount: money.New(200_000, "EUR"), CurrentAmount: money.New(10_000, "EUR"), MonthlyContribution: money.New(15_000, "EUR"), ExpectedReturnBips: 500, TargetDate: today.AddDate(2, 0, 0)},
		domain.Goal{ID: "g-noday", Name: "Someday", Kind: domain.GoalKindFinancial, FundingOrder: 3, TargetAmount: money.New(50_000, "USD"), CurrentAmount: money.New(5_000, "USD")},
		domain.Goal{ID: "g-debt", Name: "Pay Car", Kind: domain.GoalKindFinancial, FundingOrder: 4, AccountID: "loan", TargetAmount: money.New(100_000, "USD"), MonthlyContribution: money.New(10_000, "USD"), CreatedAt: today.AddDate(0, -1, 0)},
		domain.Goal{ID: "g-unrated", Name: "Trip GBP", Kind: domain.GoalKindFinancial, FundingOrder: 5, TargetAmount: money.New(50_000, "GBP"), CurrentAmount: money.New(5_000, "GBP")},
		domain.Goal{ID: "g-paused", Name: "Paused", Kind: domain.GoalKindFinancial, FundingOrder: 6, TargetAmount: money.New(50_000, "USD"), PausedUntil: today.AddDate(0, 3, 0)},
		domain.Goal{ID: "g-done", Name: "Done", Kind: domain.GoalKindFinancial, FundingOrder: 7, TargetAmount: money.New(10_000, "USD"), CurrentAmount: money.New(10_000, "USD")},
	)

	svc := service{k: f.Kernel}
	_, err := kernel.Query(t.Context(), f.Kernel, func(r kernel.Reader) (struct{}, error) {
		in, err := svc.read(r)
		if err != nil {
			return struct{}{}, err
		}
		for _, id := range []string{"g-flat", "g-grow", "g-noday", "g-debt"} {
			g, ok := in.Goal(id)
			if !ok {
				t.Fatalf("missing goal %s", id)
			}
			amounts, err := stops(g, in.Rates.TwoDecimals)
			if err != nil {
				return struct{}{}, err
			}
			var tp *trialPlan
			if g.DebtID == "" {
				tp, err = in.newTrialPlan(g)
				if err != nil {
					return struct{}{}, err
				}
			}
			for _, amt := range amounts {
				want, err := in.stop(g, amt)
				if err != nil {
					t.Fatalf("%s amt=%d ref: %v", id, amt, err)
				}
				got := want
				if tp != nil {
					got, err = in.stopFast(g, amt, tp)
					if err != nil {
						t.Fatalf("%s amt=%d fast: %v", id, amt, err)
					}
				}
				if !reflect.DeepEqual(got, want) {
					t.Fatalf("%s amt=%d differs:\ngot:  %+v\nwant: %+v", id, amt, got, want)
				}
			}
		}
		return struct{}{}, nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestRowNowOutcomeMatchesTrialNowStop(t *testing.T) {
	f := kerneltest.New(t)
	today := f.Today()
	f.Store.Write(t, "settings", "app", settings.Settings{BaseCurrency: "USD"})
	kerneltest.Seed(t, f, kernel.Accounts,
		domain.Account{ID: "chk", Name: "Checking", Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "USD", OpeningBalance: money.New(500_000, "USD")},
	)
	// Seed 4 months leaving ~$200/mo free so the first goal ($700/mo) is short (TooMuch != nil).
	for m := 1; m <= 4; m++ {
		d := time.Date(today.Year(), today.Month(), 15, 0, 0, 0, 0, time.UTC).AddDate(0, -m, 0)
		kerneltest.Seed(t, f, kernel.Transactions,
			domain.Transaction{ID: "inc-" + d.Format("200601"), AccountID: "chk", Date: d, Amount: money.New(300_000, "USD"), Source: domain.TxnSourceManual},
			domain.Transaction{ID: "exp-" + d.Format("200601"), AccountID: "chk", Date: d, Amount: money.New(-280_000, "USD"), Source: domain.TxnSourceManual},
		)
	}
	kerneltest.Seed(t, f, kernel.Goals,
		domain.Goal{ID: "g-short", Name: "Baby fund", Kind: domain.GoalKindFinancial, FundingOrder: 1, TargetAmount: money.New(1_200_000, "USD"), CurrentAmount: money.New(500_000, "USD"), MonthlyContribution: money.New(70_000, "USD"), TargetDate: today.AddDate(0, 10, 0)},
		domain.Goal{ID: "g-noday", Name: "Someday", Kind: domain.GoalKindFinancial, FundingOrder: 2, TargetAmount: money.New(50_000, "USD"), CurrentAmount: money.New(5_000, "USD")},
	)

	api := New(f.Kernel)
	page, err := api.Page(t.Context(), View{})
	if err != nil {
		t.Fatal(err)
	}
	checkedShort := false
	for _, group := range page.Groups {
		for _, row := range group.Rows {
			if len(row.Stops) == 0 {
				continue
			}
			trial, err := api.Trial(t.Context(), row.ID)
			if err != nil {
				t.Fatalf("Trial(%s): %v", row.ID, err)
			}
			want := trial.Stops[trial.Now].Outcome
			if !reflect.DeepEqual(row.NowOutcome, want) {
				t.Fatalf("%s NowOutcome = %+v, want %+v", row.ID, row.NowOutcome, want)
			}
			if row.ID == "g-short" {
				if row.NowOutcome.TooMuch == nil || !row.NowOutcome.TooMuch.IsPositive() {
					t.Fatalf("g-short expected TooMuch > 0, got %+v", row.NowOutcome)
				}
				checkedShort = true
			}
		}
	}
	if !checkedShort {
		t.Fatal("g-short row was not checked")
	}
}
