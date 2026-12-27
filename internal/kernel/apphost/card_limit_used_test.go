// SPDX-License-Identifier: MIT

package apphost

import (
	"io"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/accountview"
	"github.com/monstercameron/CashFlux/internal/appstate"
	"github.com/monstercameron/CashFlux/internal/carduse"
	"github.com/monstercameron/CashFlux/internal/credithealth"
	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel/credit"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/store"
)

func TestCardLimitUtilizationAgreesAcrossAccountsCreditAccountViewAndCreditHealth(t *testing.T) {
	now := time.Date(2026, 3, 15, 12, 0, 0, 0, time.UTC)
	for _, tc := range []struct {
		name string
		owed int64
		want int
	}{
		{"over_30_percent", 300_01, 31},
		{"over_100_percent", 1_000_01, 101},
		{"one_dollar", 1_00, 1},
		{"zero", 0, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			card := domain.Account{
				ID: "card", Name: "Visa", Class: domain.ClassLiability, Type: domain.TypeCreditCard, Currency: "USD",
				OpeningBalance: money.New(-tc.owed, "USD"), CreditLimit: money.New(1_000_00, "USD"),
			}
			app, err := appstate.New(io.Discard, false)
			if err != nil {
				t.Fatal(err)
			}
			app.SetClock(func() time.Time { return now })
			if err := app.Store().Load(store.Dataset{
				Settings: store.Settings{BaseCurrency: "USD"},
				Accounts: []domain.Account{card},
			}); err != nil {
				t.Fatal(err)
			}
			h, err := New(app, Options{})
			if err != nil {
				t.Fatal(err)
			}
			want, ok, err := carduse.Percent(tc.owed, 1_000_00)
			if err != nil || !ok || want != tc.want {
				t.Fatalf("carduse.Percent=%d,%v,%v want %d", want, ok, err, tc.want)
			}
			cp, err := h.Credit.Page(t.Context(), credit.View{})
			if err != nil {
				t.Fatal(err)
			}
			ad, err := h.Accounts.Details(t.Context(), "card", 30)
			if err != nil {
				t.Fatal(err)
			}
			if ad.LimitUsed == nil || *ad.LimitUsed != want || cp.Cards[0].Percent != want {
				t.Errorf("owed=%d: Credit=%d%%, Accounts=%v, want %d%%", tc.owed, cp.Cards[0].Percent, ad.LimitUsed, want)
			}
			prof := accountview.BuildAccountProfile(card, money.New(-tc.owed, "USD"))
			if !prof.HasUtilization || prof.UtilPct != want {
				t.Errorf("owed=%d: accountview.UtilPct=%d%%, want %d%%", tc.owed, prof.UtilPct, want)
			}
			ch := credithealth.EvaluateWithRates(credithealth.Inputs{
				Accounts: []domain.Account{card},
				Balances: map[string]int64{"card": -tc.owed},
				Now:      now,
			}, currency.Rates{Base: "USD"})
			if ch.UtilErr != nil || int(ch.UtilPct) != want || int(ch.Cards[0].UtilPct) != want {
				t.Errorf("owed=%d: credithealth UtilPct=%d card=%d err=%v, want %d%%", tc.owed, ch.UtilPct, ch.Cards[0].UtilPct, ch.UtilErr, want)
			}
		})
	}
}
