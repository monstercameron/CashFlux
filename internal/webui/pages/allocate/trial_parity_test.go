// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package allocate

import (
	"slices"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/allocation"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/settings"
)

// TestPreviewStopsMatchKernelTrial verifies that previewStops returns the exact same stops as
// allocation.Trial for 0, odd amounts, and the maximum (capped and uncapped), and that setting
// each of them via Plan yields shown == set == saved.
func TestPreviewStopsMatchKernelTrial(t *testing.T) {
	ctx := t.Context()
	day := time.Date(2026, time.March, 17, 0, 0, 0, 0, time.UTC)
	usd := func(c int64) money.Money { return money.New(c, "USD") }
	holds := func(id string, kind domain.AccountType, bal money.Money, apy float64) domain.Account {
		return domain.Account{
			ID: id, Name: id, Class: domain.ClassAsset, Type: kind,
			Currency: bal.Currency, OpeningBalance: bal, APY: apy,
			OwnerID: domain.GroupOwnerID, BalanceAsOf: day,
		}
	}
	owes := func(id string, bal money.Money, apr float64) domain.Account {
		return domain.Account{
			ID: id, Name: id, Class: domain.ClassLiability, Type: domain.TypeCreditCard,
			LiabilitySign: domain.LiabilityNegativeOwed, InterestRateAPR: domain.APR(apr),
			Currency: bal.Currency, OpeningBalance: bal,
			OwnerID: domain.GroupOwnerID, BalanceAsOf: day,
		}
	}
	wish := func(id string, target money.Money) domain.Goal {
		return domain.Goal{
			ID: id, Name: id, TargetAmount: target, CurrentAmount: money.Zero(target.Currency),
			OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared,
		}
	}

	cases := []struct {
		name     string
		base     string
		accounts []domain.Account
		goals    []domain.Goal
		amount   money.Money
		placeID  string
		fixed    map[string]money.Money
	}{
		{
			name:     "capped debt and odd split",
			accounts: []domain.Account{holds("chk", domain.TypeChecking, usd(1000_00), 0), owes("visa", usd(-20_00), 22)},
			goals:    []domain.Goal{wish("trip", usd(100_00))},
			amount:   usd(49_94),
			placeID:  "goal:trip",
		},
		{
			name:     "uncapped odd amount",
			accounts: []domain.Account{holds("chk", domain.TypeChecking, usd(1000_00), 0), holds("sav", domain.TypeSavings, usd(0), 4)},
			amount:   usd(123_45),
			placeID:  "account:sav",
		},
		{
			name:     "zero-decimal JPY",
			base:     "JPY",
			accounts: []domain.Account{holds("chk", domain.TypeChecking, money.New(50000, "JPY"), 0), holds("sav", domain.TypeSavings, money.New(0, "JPY"), 1)},
			amount:   money.New(12345, "JPY"),
			placeID:  "account:sav",
		},
		{
			name:     "with fixed other place",
			accounts: []domain.Account{holds("chk", domain.TypeChecking, usd(1000_00), 0), owes("visa", usd(-80_00), 22)},
			goals:    []domain.Goal{wish("trip", usd(100_00))},
			amount:   usd(50_00),
			placeID:  "account:visa",
			fixed:    map[string]money.Money{"goal:trip": usd(40_00)},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := kerneltest.New(t)
			f.Clock.Set(day)
			if tc.base != "" {
				if _, err := f.Kernel.Do(ctx, kernel.Command{Name: "test.base", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
					return kernel.PutSettings(tx, settings.Settings{BaseCurrency: tc.base})
				}}); err != nil {
					t.Fatal(err)
				}
			}
			kerneltest.Seed(t, f, kernel.Accounts, tc.accounts...)
			if len(tc.goals) > 0 {
				kerneltest.Seed(t, f, kernel.Goals, tc.goals...)
			}
			api := allocation.New(f.Kernel)
			ask := allocation.Ask{Amount: &tc.amount, FromAccountID: "chk", Fixed: tc.fixed}
			plan, err := api.Plan(ctx, ask)
			if err != nil {
				t.Fatal(err)
			}
			tr, err := api.Trial(ctx, ask, tc.placeID)
			if err != nil {
				t.Fatal(err)
			}
			got, gotNow := previewStops(sheet{ask: ask, Plan: plan}, tc.placeID)
			want := make([]money.Money, len(tr.Stops))
			for i, st := range tr.Stops {
				want[i] = st.Amount
			}
			if !slices.Equal(got, want) || gotNow != tr.Now {
				t.Fatalf("previewStops mismatch:\n got (now=%d): %v\nwant (now=%d): %v", gotNow, got, tr.Now, want)
			}
			// Verify 0, odd/mid, and maximum: shown == set == saved.
			for _, idx := range []int{0, gotNow, len(got) - 1} {
				set := got[idx]
				fixed := map[string]money.Money{}
				for k, v := range tc.fixed {
					fixed[k] = v
				}
				fixed[tc.placeID] = set
				saved, err := api.Plan(ctx, allocation.Ask{Amount: &tc.amount, FromAccountID: "chk", Fixed: fixed})
				if err != nil {
					t.Fatal(err)
				}
				p := sheet{Plan: saved}.find(tc.placeID)
				if p == nil || p.Gets == nil || *p.Gets != set {
					t.Fatalf("idx=%d set=%v: Plan saved %+v", idx, set, p)
				}
				if tr.Stops[idx].Amount != set {
					t.Fatalf("idx=%d set=%v: Trial stop=%v", idx, set, tr.Stops[idx].Amount)
				}
			}
		})
	}
}
