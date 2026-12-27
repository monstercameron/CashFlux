// SPDX-License-Identifier: MIT

package apphost

import (
	"io"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/appstate"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/goals"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/store"
)

func TestUnratedDebtGoalNeverSavesDisplaySentinel(t *testing.T) {
	setup := func(t *testing.T) *Host {
		t.Helper()
		now := time.Date(2026, 3, 15, 12, 0, 0, 0, time.UTC)
		app, err := appstate.New(io.Discard, false)
		if err != nil {
			t.Fatal(err)
		}
		app.SetClock(func() time.Time { return now })
		if err := app.Store().Load(store.Dataset{
			Settings: store.Settings{BaseCurrency: "USD"},
			Accounts: []domain.Account{
				{ID: "chf-loan", Name: "Swiss Loan", Class: domain.ClassLiability, Type: domain.TypeLoan, Currency: "CHF", OpeningBalance: money.New(-5_000_00, "CHF")},
			},
			Goals: []domain.Goal{
				{ID: "g-chf", Name: "Pay off Swiss Loan", AccountID: "chf-loan", TargetAmount: money.New(5_000_00, "USD"),
					CreatedAt: time.Date(2026, 3, 1, 0, 0, 0, 0, time.UTC)},
			},
		}); err != nil {
			t.Fatal(err)
		}
		h, err := New(app, Options{})
		if err != nil {
			t.Fatal(err)
		}
		return h
	}

	t.Run("finish", func(t *testing.T) {
		h := setup(t)
		if _, err := h.Goals.Finish(t.Context(), "g-chf"); err != nil {
			t.Fatal(err)
		}
		stored, err := kernel.Query(t.Context(), h.Kernel, func(r kernel.Reader) (domain.Goal, error) {
			return kernel.Require(r, kernel.Goals, "g-chf")
		})
		if err != nil {
			t.Fatal(err)
		}
		if stored.CurrentAmount != money.Zero("USD") {
			t.Errorf("Goals.Finish persisted display sentinel on USD goal: CurrentAmount=%v (want 0 USD)", stored.CurrentAmount)
		}
	})

	t.Run("unlink_via_edit_and_outcome_preview", func(t *testing.T) {
		h := setup(t)
		g, err := h.Goals.Goal(t.Context(), "g-chf")
		if err != nil {
			t.Fatal(err)
		}
		draft := g.Form.Draft
		draft.AccountID = ""
		draft.Day = time.Date(2026, 8, 1, 0, 0, 0, 0, time.UTC)
		out, err := h.Goals.Outcome(t.Context(), goals.OutcomeAsk{Draft: &draft})
		if err != nil {
			t.Fatal(err)
		}
		if out.Monthly == nil || !out.Monthly.IsPositive() {
			t.Errorf("unlinking unrated debt goal leaked sentinel into Outcome preview: %+v", out)
		}
		if _, err := h.Goals.Edit(t.Context(), goals.Edit{Draft: draft, Stamp: g.Form.Stamp}); err != nil {
			t.Fatal(err)
		}
		stored, err := kernel.Query(t.Context(), h.Kernel, func(r kernel.Reader) (domain.Goal, error) {
			return kernel.Require(r, kernel.Goals, "g-chf")
		})
		if err != nil {
			t.Fatal(err)
		}
		if stored.CurrentAmount != money.Zero("USD") {
			t.Errorf("unlinking unrated debt goal persisted display sentinel: CurrentAmount=%v (want 0 USD)", stored.CurrentAmount)
		}
	})
}
