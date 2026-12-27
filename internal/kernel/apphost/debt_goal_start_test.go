// SPDX-License-Identifier: MIT

package apphost

import (
	"io"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/appstate"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/accounts"
	"github.com/monstercameron/CashFlux/internal/kernel/goals"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/store"
)

// debtHouse opens the app at noon of 15 March 2026 with a checking account, a car loan and what else is given.
func debtHouse(t *testing.T, now *time.Time, data store.Dataset) *Host {
	t.Helper()
	*now = time.Date(2026, 3, 15, 12, 0, 0, 0, time.UTC)
	rate := 6.0
	data.Settings.BaseCurrency = "USD"
	data.Accounts = append(data.Accounts,
		domain.Account{ID: "chk", Name: "Checking", OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared, Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "USD", OpeningBalance: money.New(9_000_00, "USD")},
		domain.Account{ID: "loan", Name: "Car Loan", OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared, Class: domain.ClassLiability, Type: domain.TypeLoan, Currency: "USD",
			OpeningBalance: money.New(-5_000_00, "USD"), InterestRateAPR: &rate, MinPayment: money.New(500_00, "USD"), DueDayOfMonth: 15})
	app, err := appstate.New(io.Discard, false)
	if err != nil {
		t.Fatal(err)
	}
	app.SetClock(func() time.Time { return *now })
	if err := app.Store().Load(data); err != nil {
		t.Fatal(err)
	}
	h, err := New(app, Options{})
	if err != nil {
		t.Fatal(err)
	}
	return h
}

func record[T any](t *testing.T, h *Host, of kernel.Collection[T], id string) T {
	t.Helper()
	out, err := kernel.Query(t.Context(), h.Kernel, func(r kernel.Reader) (T, error) { return kernel.Require(r, of, id) })
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// What is learned later about the time before a goal is no payment towards it: a corrected opening amount, and
// a payment of last week that is entered today.
func TestDebtGoalCountsNothingFromBeforeItBegan(t *testing.T) {
	for name, learn := range map[string]func(*testing.T, *Host, time.Time){
		"a corrected opening amount": func(t *testing.T, h *Host, _ time.Time) {
			form, err := h.Accounts.Form(t.Context(), "loan")
			if err != nil {
				t.Fatal(err)
			}
			edit := accounts.Edit{Draft: form.Draft, Stamp: form.Stamp}
			edit.ID, edit.Start = "loan", nil
			edit.Opening = money.New(-4_500_00, "USD")
			if _, err := h.Accounts.Edit(t.Context(), edit); err != nil {
				t.Fatal(err)
			}
		},
		"an older payment entered later": func(t *testing.T, h *Host, now time.Time) {
			if _, err := h.Accounts.Transfer(t.Context(), accounts.Transfer{ID: "old", FromAccountID: "chk", ToAccountID: "loan",
				Amount: money.New(500_00, "USD"), Day: now.AddDate(0, 0, -7)}); err != nil {
				t.Fatal(err)
			}
		},
	} {
		t.Run(name, func(t *testing.T) {
			var now time.Time
			h := debtHouse(t, &now, store.Dataset{})
			target := money.New(1_000_00, "USD")
			if _, err := h.Goals.Add(t.Context(), goals.Draft{ID: "g", Name: "Pay down the car", Measure: goals.Money, Currency: "USD", Target: &target, AccountID: "loan"}); err != nil {
				t.Fatal(err)
			}
			learn(t, h, now)
			for range 2 {
				page, err := h.Goals.Goal(t.Context(), "g")
				if err != nil {
					t.Fatal(err)
				}
				if page.Have.Amount != 0 {
					t.Errorf("on %s the goal has %v without a payment", now.Format(dateutil.Layout), page.Have)
				}
				now = now.AddDate(0, 0, 5)
			}
		})
	}
}
