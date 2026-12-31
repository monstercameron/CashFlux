// SPDX-License-Identifier: MIT

package accounts_test

import (
	"errors"
	"math"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/accounts"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/money"
)

func TestMarketValuationHistoryPreviewAndRemoveWithUndo(t *testing.T) {
	f := kerneltest.New(t, func(c *kernel.Config) { c.Reactions, c.Invariants = accounts.Reactions(), accounts.Invariants() })
	today := time.Date(2026, time.December, 15, 12, 0, 0, 0, time.UTC)
	f.Clock.Set(today)
	api := accounts.New(f.Kernel)
	ctx := t.Context()

	jan1 := time.Date(2026, time.January, 1, 0, 0, 0, 0, time.UTC)
	may10 := time.Date(2026, time.May, 10, 0, 0, 0, 0, time.UTC)
	sep20 := time.Date(2026, time.September, 20, 0, 0, 0, 0, time.UTC)
	dec15 := time.Date(2026, time.December, 15, 0, 0, 0, 0, time.UTC)

	kerneltest.Seed(t, f, kernel.Accounts,
		domain.Account{ID: "home", Name: "Residence", Class: domain.ClassAsset, Type: domain.TypeProperty, Currency: "USD",
			OpeningBalance: usd(200_000_00), KnownSince: jan1, BalanceAsOf: jan1, OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared},
		domain.Account{ID: "car", Name: "Sedan", Class: domain.ClassAsset, Type: domain.TypeVehicle, Currency: "USD",
			OpeningBalance: usd(18_000_00), KnownSince: jan1, BalanceAsOf: jan1, OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared},
		domain.Account{ID: "brok", Name: "Brokerage", Class: domain.ClassAsset, Type: domain.TypeInvestment, Currency: "USD",
			OpeningBalance: usd(20_000_00), KnownSince: jan1, BalanceAsOf: jan1, OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared},
		domain.Account{ID: "chk", Name: "Checking", Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "USD",
			OpeningBalance: usd(5_000_00), KnownSince: jan1, BalanceAsOf: jan1, OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared},
	)

	// Record two market valuations on Residence (appreciation) and Sedan (up then down).
	if _, err := api.SetBalance(ctx, "home", accounts.BalanceUpdate{EntryID: "h1", Target: usd(225_000_00), Day: may10, Description: "County appraisal"}); err != nil {
		t.Fatalf("SetBalance(home may10): %v", err)
	}
	if _, err := api.SetBalance(ctx, "home", accounts.BalanceUpdate{EntryID: "h2", Target: usd(260_000_00), Day: sep20, Description: "Zillow"}); err != nil {
		t.Fatalf("SetBalance(home sep20): %v", err)
	}
	if _, err := api.SetBalance(ctx, "car", accounts.BalanceUpdate{EntryID: "c1", Target: usd(21_000_00), Day: may10, Description: "Balance adjustment"}); err != nil {
		t.Fatalf("SetBalance(car may10): %v", err)
	}
	if _, err := api.SetBalance(ctx, "car", accounts.BalanceUpdate{EntryID: "c2", Target: usd(20_100_00), Day: sep20, Description: "KBB"}); err != nil {
		t.Fatalf("SetBalance(car sep20): %v", err)
	}

	// PreviewBalance on Residence reports Valued=true and exact integer ChangeBPS (+520000 / 26000000 = +200 bps = +2.0%).
	prev, err := api.PreviewBalance(ctx, "home", accounts.BalanceUpdate{Target: usd(265_200_00), Day: dec15, Description: "Zillow"})
	if err != nil {
		t.Fatalf("PreviewBalance(home): %v", err)
	}
	if !prev.Valued || prev.Difference.Amount != 5_200_00 || prev.ChangeBPS == nil || *prev.ChangeBPS != 200 {
		t.Fatalf("PreviewBalance = Valued:%v Diff:%v BPS:%v, want true / 520000 / 200", prev.Valued, prev.Difference, prev.ChangeBPS)
	}

	// Residence Details has newest-first Valuations and exact TotalGain (+$60,000, +3000 bps = +30.0%).
	det, err := api.Details(ctx, "home", 0)
	if err != nil {
		t.Fatalf("Details(home): %v", err)
	}
	if !det.Valued || len(det.Valuations) != 3 {
		t.Fatalf("home Valued=%v len(Valuations)=%d, want true / 3", det.Valued, len(det.Valuations))
	}
	if det.TotalGain == nil || det.TotalGain.Amount != 60_000_00 || det.TotalGainBPS == nil || *det.TotalGainBPS != 3000 {
		t.Fatalf("home TotalGain=%v BPS=%v, want 6000000 / 3000", det.TotalGain, det.TotalGainBPS)
	}
	if v0 := det.Valuations[0]; !v0.Day.Equal(sep20) || v0.Value.Amount != 260_000_00 || v0.Change.Amount != 35_000_00 || v0.Source != "Zillow" || v0.Starting {
		t.Fatalf("home Valuations[0] = %+v", v0)
	}
	if v1 := det.Valuations[1]; !v1.Day.Equal(may10) || v1.Value.Amount != 225_000_00 || v1.Change.Amount != 25_000_00 || v1.Source != "County appraisal" {
		t.Fatalf("home Valuations[1] = %+v", v1)
	}
	if v2 := det.Valuations[2]; !v2.Starting || v2.Value.Amount != 200_000_00 {
		t.Fatalf("home Valuations[2] = %+v", v2)
	}

	// Generic placeholder text ("Balance adjustment") is hidden as empty Source, while "KBB" is kept.
	carDet, err := api.Details(ctx, "car", 0)
	if err != nil {
		t.Fatalf("Details(car): %v", err)
	}
	if carDet.Valuations[0].Source != "KBB" || carDet.Valuations[0].Change.Amount != -900_00 || carDet.Valuations[1].Source != "" {
		t.Fatalf("car Valuations = %+v", carDet.Valuations)
	}

	// Brokerage separates real cash transfers from market change:
	// Opening $20,000 + $3,000 contribution - $10,000 withdrawal = $13,000 cash basis;
	// Market value $15,600 => +$2,600 (+13.0% on opening) pure market gain.
	jul15 := time.Date(2026, time.July, 15, 0, 0, 0, 0, time.UTC)
	kerneltest.Seed(t, f, kernel.Transactions,
		domain.Transaction{ID: "contrib", AccountID: "brok", Date: may10, Amount: usd(3_000_00), TransferAccountID: "chk", TransferGroupID: "g-c"},
		domain.Transaction{ID: "contrib-chk", AccountID: "chk", Date: may10, Amount: usd(-3_000_00), TransferAccountID: "brok", TransferGroupID: "g-c"},
		domain.Transaction{ID: "withdraw", AccountID: "brok", Date: jul15, Amount: usd(-10_000_00), TransferAccountID: "chk", TransferGroupID: "g-w"},
		domain.Transaction{ID: "withdraw-chk", AccountID: "chk", Date: jul15, Amount: usd(10_000_00), TransferAccountID: "brok", TransferGroupID: "g-w"},
	)
	if _, err := api.SetBalance(ctx, "brok", accounts.BalanceUpdate{EntryID: "b1", Target: usd(15_600_00), Day: sep20, Description: "Brokerage statement"}); err != nil {
		t.Fatalf("SetBalance(brok): %v", err)
	}
	brokDet, err := api.Details(ctx, "brok", 0)
	if err != nil {
		t.Fatalf("Details(brok): %v", err)
	}
	if brokDet.TotalGain == nil || brokDet.TotalGain.Amount != 2_600_00 || brokDet.Valuations[0].Change.Amount != 2_600_00 {
		t.Fatalf("brok market gain = TotalGain:%v Valuations[0]:%+v, want +260000", brokDet.TotalGain, brokDet.Valuations[0])
	}

	// Stale stamp cannot delete a valuation after another edit updated the account.
	staleStamp := det.Valuations[0].Stamp
	if _, err := api.SetBalance(ctx, "home", accounts.BalanceUpdate{
		EntryID: "v3", Target: usd(270_000_00), Day: sep20, Description: "Updated estimate",
	}); err != nil {
		t.Fatalf("SetBalance updated sep20: %v", err)
	}
	if _, err := api.RemoveValuation(ctx, "home", sep20, staleStamp); !errors.Is(err, kernel.ErrConflict) {
		t.Fatalf("RemoveValuation with stale stamp = %v, want ErrConflict", err)
	}
	// Fresh stamp removes the Sep 20 home valuation, drops balance back to $225,000, and Undo restores $270,000.
	freshHome, err := api.Details(ctx, "home", 0)
	if err != nil {
		t.Fatalf("Details(home) fresh: %v", err)
	}
	rec, err := api.RemoveValuation(ctx, "home", sep20, freshHome.Valuations[0].Stamp)
	if err != nil {
		t.Fatalf("RemoveValuation(home, sep20): %v", err)
	}
	afterDel, err := api.Details(ctx, "home", 0)
	if err != nil {
		t.Fatalf("Details(home) after remove: %v", err)
	}
	if len(afterDel.Valuations) != 2 || afterDel.Row.Amount == nil || afterDel.Row.Amount.Amount != 225_000_00 {
		t.Fatalf("after RemoveValuation: len=%d amount=%v, want 2 / 22500000", len(afterDel.Valuations), afterDel.Row.Amount)
	}
	if _, err := f.Undo(ctx, rec); err != nil {
		t.Fatalf("Undo(RemoveValuation): %v", err)
	}
	afterUndo, err := api.Details(ctx, "home", 0)
	if err != nil {
		t.Fatalf("Details(home) after undo: %v", err)
	}
	if len(afterUndo.Valuations) != 3 || afterUndo.Row.Amount == nil || afterUndo.Row.Amount.Amount != 270_000_00 {
		t.Fatalf("after Undo(RemoveValuation): len=%d amount=%v, want 3 / 27000000", len(afterUndo.Valuations), afterUndo.Row.Amount)
	}

	// Error cases: missing day, non-valued checking account, zero day, archived account.
	curStamp := afterUndo.Valuations[0].Stamp
	if _, err := api.RemoveValuation(ctx, "home", dec15, curStamp); !errors.Is(err, kernel.ErrNotFound) {
		t.Fatalf("RemoveValuation missing day = %v, want ErrNotFound", err)
	}
	chkForm, err := api.Form(ctx, "chk")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := api.RemoveValuation(ctx, "chk", sep20, chkForm.Stamp); !errors.Is(err, kernel.ErrInvalid) {
		t.Fatalf("RemoveValuation on checking = %v, want ErrInvalid", err)
	}
	if _, err := api.RemoveValuation(ctx, "home", time.Time{}, curStamp); !errors.Is(err, kernel.ErrInvalid) {
		t.Fatalf("RemoveValuation zero day = %v, want ErrInvalid", err)
	}
	if _, err := api.SetArchived(ctx, "car", true); err != nil {
		t.Fatal(err)
	}
	carForm, err := api.Form(ctx, "car")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := api.RemoveValuation(ctx, "car", sep20, carForm.Stamp); !errors.Is(err, kernel.ErrInvalid) {
		t.Fatalf("RemoveValuation archived = %v, want ErrInvalid", err)
	}
	// Checking account has Valued=false and no Valuations.
	chkDet, err := api.Details(ctx, "chk", 0)
	if err != nil || chkDet.Valued || len(chkDet.Valuations) != 0 {
		t.Fatalf("checking Details = Valued:%v len:%d err:%v, want false/0/nil", chkDet.Valued, len(chkDet.Valuations), err)
	}
	_ = money.Zero("USD")
}

func TestValuationsOverflowReturnsErrorNotPartialTotal(t *testing.T) {
	jan1 := time.Date(2026, time.January, 1, 0, 0, 0, 0, time.UTC)
	feb1 := time.Date(2026, time.February, 1, 0, 0, 0, 0, time.UTC)
	mar1 := time.Date(2026, time.March, 1, 0, 0, 0, 0, time.UTC)
	today := time.Date(2026, time.December, 15, 12, 0, 0, 0, time.UTC)

	tests := []struct {
		name    string
		opening int64
		said    []domain.SaidBalance
		txns    []domain.Transaction
	}{
		{
			name:    "raw delta overflow",
			opening: -math.MaxInt64,
			said:    []domain.SaidBalance{{Day: feb1, Minor: 100}},
		},
		{
			name:    "cash flow sum overflow",
			opening: -math.MaxInt64,
			said:    []domain.SaidBalance{{Day: feb1, Minor: 1_000_00}},
			txns: []domain.Transaction{
				{ID: "t1", AccountID: "prop", Date: jan1.AddDate(0, 0, 5), Amount: usd(math.MaxInt64/2 + 10)},
				{ID: "t2", AccountID: "prop", Date: jan1.AddDate(0, 0, 6), Amount: usd(math.MaxInt64/2 + 10)},
			},
		},
		{
			name:    "market delta subtraction overflow",
			opening: 0,
			said:    []domain.SaidBalance{{Day: feb1, Minor: money.MaxKept}},
			txns: []domain.Transaction{
				{ID: "t1", AccountID: "prop", Date: jan1.AddDate(0, 0, 5), Amount: usd(-math.MaxInt64)},
			},
		},
		{
			name:    "total market gain accumulation overflow",
			opening: 0,
			said: []domain.SaidBalance{
				{Day: feb1, Minor: money.MaxKept},
				{Day: mar1, Minor: money.MaxKept},
			},
			txns: []domain.Transaction{
				{ID: "t1", AccountID: "prop", Date: jan1.AddDate(0, 0, 5), Amount: usd(-math.MaxInt64 + money.MaxKept)},
				{ID: "t2", AccountID: "prop", Date: feb1.AddDate(0, 0, 5), Amount: usd(-1)},
			},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			f := kerneltest.New(t, func(c *kernel.Config) { c.Reactions, c.Invariants = accounts.Reactions(), accounts.Invariants() })
			f.Clock.Set(today)
			api := accounts.New(f.Kernel)

			kerneltest.Seed(t, f, kernel.Accounts, domain.Account{
				ID: "prop", Name: "Property", Class: domain.ClassAsset, Type: domain.TypeProperty, Currency: "USD",
				OpeningBalance: usd(tc.opening), KnownSince: jan1, BalanceAsOf: jan1,
				SaidBalances: tc.said, OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared,
			})
			if len(tc.txns) > 0 {
				kerneltest.Seed(t, f, kernel.Transactions, tc.txns...)
			}
			det, err := api.Details(t.Context(), "prop", 0)
			if !errors.Is(err, money.ErrOverflow) {
				t.Fatalf("Details() err = %v, want ErrOverflow (got Valuations=%+v TotalGain=%v)", err, det.Valuations, det.TotalGain)
			}
		})
	}
}
