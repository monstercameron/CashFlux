// SPDX-License-Identifier: MIT

package apphost_test

import (
	"io"
	"slices"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/appstate"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/accounts"
	"github.com/monstercameron/CashFlux/internal/kernel/apphost"
	"github.com/monstercameron/CashFlux/internal/kernel/dashboard"
	"github.com/monstercameron/CashFlux/internal/kernel/networth"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/widgetcfg"
)

// TestMissingExchangeRatesScopedBySideAcrossPages checks that Accounts, Net worth (new and old),
// and Home (new and old) all apply the same rule for missing exchange rates: each side lists only
// the unrated currencies of non-zero counting accounts standing on that side, and net lists their
// union.
func TestMissingExchangeRatesScopedBySideAcrossPages(t *testing.T) {
	now := time.Date(2026, 3, 31, 15, 0, 0, 0, time.UTC)
	cases := []struct {
		name    string
		extra   []domain.Account
		wantOwn []string
		wantOwe []string
		wantNet []string
	}{
		{
			name: "unrated asset only",
			extra: []domain.Account{
				{ID: "a-chf", Name: "Swiss Cash", Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "CHF", OpeningBalance: money.New(500_00, "CHF"), OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared},
			},
			wantOwn: []string{"CHF"},
			wantOwe: nil,
			wantNet: []string{"CHF"},
		},
		{
			name: "unrated debt only",
			extra: []domain.Account{
				{ID: "a-gbp", Name: "UK Card", Class: domain.ClassLiability, Type: domain.TypeCreditCard, LiabilitySign: domain.LiabilityPositiveOwed, Currency: "GBP", OpeningBalance: money.New(250_00, "GBP"), OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared},
			},
			wantOwn: nil,
			wantOwe: []string{"GBP"},
			wantNet: []string{"GBP"},
		},
		{
			name: "overdrawn checking is owed and overpaid card is owned",
			extra: []domain.Account{
				{ID: "a-jpy", Name: "Overdrawn Yen", Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "JPY", OpeningBalance: money.New(-4000, "JPY"), OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared},
				{ID: "a-cad", Name: "Overpaid CAD Card", Class: domain.ClassLiability, Type: domain.TypeCreditCard, LiabilitySign: domain.LiabilityNegativeOwed, Currency: "CAD", OpeningBalance: money.New(80_00, "CAD"), OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared},
			},
			wantOwn: []string{"CAD"},
			wantOwe: []string{"JPY"},
			wantNet: []string{"CAD", "JPY"},
		},
		{
			name: "zero-balance and excluded unrated accounts are omitted",
			extra: []domain.Account{
				{ID: "a-bhd", Name: "Empty Dinar", Class: domain.ClassAsset, Type: domain.TypeSavings, Currency: "BHD", OpeningBalance: money.New(0, "BHD"), OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared},
				{ID: "a-aud", Name: "Excluded AUD", Class: domain.ClassAsset, Type: domain.TypeSavings, Currency: "AUD", OpeningBalance: money.New(500_00, "AUD"), ExcludeFromNetWorth: true, OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared},
			},
			wantOwn: nil,
			wantOwe: nil,
			wantNet: nil,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			app, err := appstate.New(io.Discard, false)
			if err != nil {
				t.Fatalf("appstate.New: %v", err)
			}
			app.SetClock(func() time.Time { return now })
			h, err := apphost.New(app, apphost.Options{})
			if err != nil {
				t.Fatalf("apphost.New: %v", err)
			}
			seed := append([]domain.Account{
				{ID: "a-usd", Name: "Checking", Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "USD", OpeningBalance: money.New(1000_00, "USD"), OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared},
				{ID: "a-card", Name: "Card", Class: domain.ClassLiability, Type: domain.TypeCreditCard, LiabilitySign: domain.LiabilityPositiveOwed, Currency: "USD", OpeningBalance: money.New(100_00, "USD"), OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared},
			}, tc.extra...)
			if _, err := h.Kernel.Do(t.Context(), kernel.Command{
				Name: "test.seed", Needs: kernel.EditRecords,
				Plan: func(tx *kernel.Tx) error {
					for _, a := range seed {
						if err := kernel.Put(tx, kernel.Accounts, a); err != nil {
							return err
						}
					}
					return nil
				},
			}); err != nil {
				t.Fatal(err)
			}

			acctPage, err := h.Accounts.Page(t.Context(), accounts.View{})
			if err != nil {
				t.Fatalf("Accounts.Page: %v", err)
			}
			nwPage, err := h.NetWorth.Page(t.Context(), networth.View{Months: 6})
			if err != nil {
				t.Fatalf("NetWorth.Page: %v", err)
			}
			oldNW, err := h.OldNetWorth.OldPage(t.Context(), networth.View{Months: 6})
			if err != nil {
				t.Fatalf("OldNetWorth.OldPage: %v", err)
			}
			dashPage, err := h.Dashboard.Page(t.Context(), dashboard.View{
				Tiles: map[string]widgetcfg.Config{dashboard.TileWorth: {}},
			})
			if err != nil {
				t.Fatalf("Dashboard.Page: %v", err)
			}
			oldDash, err := h.OldDashboard.OldPage(t.Context(), dashboard.OldView{
				Start: time.Date(2026, 3, 1, 0, 0, 0, 0, time.UTC),
				End:   time.Date(2026, 4, 1, 0, 0, 0, 0, time.UTC),
			})
			if err != nil {
				t.Fatalf("OldDashboard.OldPage: %v", err)
			}

			if !slices.Equal(acctPage.Opening.Owned.Missing, tc.wantOwn) || !slices.Equal(acctPage.Opening.Owed.Missing, tc.wantOwe) {
				t.Errorf("Accounts.Opening missing owned=%v owed=%v, want %v / %v", acctPage.Opening.Owned.Missing, acctPage.Opening.Owed.Missing, tc.wantOwn, tc.wantOwe)
			}
			if !slices.Equal(nwPage.Own.Total.Missing, tc.wantOwn) || !slices.Equal(nwPage.Owe.Total.Missing, tc.wantOwe) || !slices.Equal(nwPage.Net.Missing, tc.wantNet) {
				t.Errorf("NetWorth.Page missing own=%v owe=%v net=%v, want %v / %v / %v", nwPage.Own.Total.Missing, nwPage.Owe.Total.Missing, nwPage.Net.Missing, tc.wantOwn, tc.wantOwe, tc.wantNet)
			}
			if !slices.Equal(oldNW.Assets.Missing, tc.wantOwn) || !slices.Equal(oldNW.Debts.Missing, tc.wantOwe) || !slices.Equal(oldNW.Net.Missing, tc.wantNet) {
				t.Errorf("OldNetWorth.OldPage missing assets=%v debts=%v net=%v, want %v / %v / %v", oldNW.Assets.Missing, oldNW.Debts.Missing, oldNW.Net.Missing, tc.wantOwn, tc.wantOwe, tc.wantNet)
			}
			if w := dashPage.Tiles.Worth; w == nil || !slices.Equal(w.Own.Missing, tc.wantOwn) || !slices.Equal(w.Owe.Missing, tc.wantOwe) || !slices.Equal(w.Net.Missing, tc.wantNet) {
				t.Errorf("Dashboard.Tiles.Worth missing = %+v, want %v / %v / %v", w, tc.wantOwn, tc.wantOwe, tc.wantNet)
			}
			if !slices.Equal(oldDash.Worth.Assets.Missing, tc.wantOwn) || !slices.Equal(oldDash.Worth.Debts.Missing, tc.wantOwe) || !slices.Equal(oldDash.Worth.Net.Missing, tc.wantNet) {
				t.Errorf("OldDashboard.OldPage.Worth missing assets=%v debts=%v net=%v, want %v / %v / %v", oldDash.Worth.Assets.Missing, oldDash.Worth.Debts.Missing, oldDash.Worth.Net.Missing, tc.wantOwn, tc.wantOwe, tc.wantNet)
			}
		})
	}
}
