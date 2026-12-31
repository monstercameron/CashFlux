// SPDX-License-Identifier: MIT

package kernelread_test

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/kernelread"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/prefs"
	"github.com/monstercameron/CashFlux/internal/settings"
)

func TestMoveBudgetsRekeysPoolLedgerAtomically(t *testing.T) {
	f, ledgerKey := seedPoolGridFixture(t)
	was := prefs.Prefs{WeekStart: "sunday"}
	next := prefs.Prefs{WeekStart: "monday"}
	if _, err := f.Do(t.Context(), kernel.Command{
		Name:  "test.move_budgets",
		Needs: kernel.EditRecords,
		Plan: func(tx *kernel.Tx) error {
			return kernelread.MoveBudgets(tx, was, next)
		},
	}); err != nil {
		t.Fatalf("MoveBudgets: %v", err)
	}

	gotBudget := read(t, f, func(r kernel.Reader) (domain.Budget, error) {
		b, _, err := kernel.Get(r, kernel.Budgets, "groceries")
		return b, err
	})
	if gotBudget.PeriodPoolCovers["2026-03-08"] != 1500 || gotBudget.PeriodPoolCovers["2026-04-13"] != 2500 {
		t.Fatalf("budget PeriodPoolCovers = %v, want 2026-03-08=1500 and 2026-04-13=2500", gotBudget.PeriodPoolCovers)
	}
	if _, stale := gotBudget.PeriodPoolCovers["2026-04-12"]; stale {
		t.Errorf("stale key 2026-04-12 remained in PeriodPoolCovers: %v", gotBudget.PeriodPoolCovers)
	}

	gotRaw := read(t, f, func(r kernel.Reader) (string, error) {
		v, _, err := kernel.Value(r, kernel.Values, ledgerKey)
		return v, err
	})
	var gotLedger domain.OverflowPoolLedger
	if err := json.Unmarshal([]byte(gotRaw), &gotLedger); err != nil {
		t.Fatalf("unmarshal updated ledger: %v", err)
	}
	wantStarts := map[string]string{
		"d-past":  "2026-03-08",
		"d-run":   "2026-04-13",
		"d-fb":    "2026-04-13",
		"d-other": "2026-04-12",
	}
	for _, d := range gotLedger.Draws {
		if want := wantStarts[d.ID]; d.PeriodStart != want {
			t.Errorf("draw %s PeriodStart = %q, want %q", d.ID, d.PeriodStart, want)
		}
	}
}

func seedPoolGridFixture(t *testing.T) (*kerneltest.Fixture, string) {
	t.Helper()
	today := time.Date(2026, time.April, 15, 0, 0, 0, 0, time.UTC) // Wednesday
	f := kerneltest.New(t)
	f.Clock.Set(today)
	f.Store.Write(t, "settings", "app", settings.Settings{BaseCurrency: "USD"})
	f.Store.Write(t, "settingskv", kernelread.PreferencesKey, `{"weekStart":"sunday"}`)
	kerneltest.Seed(t, f, kernel.Budgets,
		domain.Budget{
			ID:            "groceries",
			Name:          "Groceries",
			Period:        domain.PeriodWeekly,
			EffectiveFrom: time.Date(2026, time.March, 1, 0, 0, 0, 0, time.UTC),
			Limit:         money.New(10000, "USD"),
			RolloverMode:  domain.RolloverPool,
			PeriodPoolCovers: map[string]int64{
				"2026-03-08": 1500, // Sunday past week (stays 2026-03-08)
				"2026-04-12": 2500, // Sunday running week (moves to Monday 2026-04-13)
			},
		},
		domain.Budget{
			ID:               "fallback",
			Name:             "Fallback",
			Period:           domain.PeriodWeekly,
			EffectiveFrom:    time.Date(2026, time.March, 1, 0, 0, 0, 0, time.UTC),
			Limit:            money.New(5000, ""), // empty currency uses settings.BaseCurrency
			RolloverMode:     domain.RolloverPool,
			PeriodPoolCovers: map[string]int64{"2026-04-12": 800},
		},
	)
	ledgerKey := "cashflux:budgets:overflow-pool:USD"
	initial := domain.OverflowPoolLedger{
		Currency: "USD",
		Draws: []domain.OverflowDraw{
			{ID: "d-past", BudgetID: "groceries", PeriodStart: "2026-03-08", At: time.Date(2026, time.March, 10, 0, 0, 0, 0, time.UTC), AmountMinor: 1500},
			{ID: "d-run", BudgetID: "groceries", PeriodStart: "2026-04-12", At: time.Date(2026, time.April, 14, 0, 0, 0, 0, time.UTC), AmountMinor: 2500},
			{ID: "d-fb", BudgetID: "fallback", PeriodStart: "2026-04-12", At: time.Date(2026, time.April, 14, 0, 0, 0, 0, time.UTC), AmountMinor: 800},
			{ID: "d-other", BudgetID: "other", PeriodStart: "2026-04-12", At: time.Date(2026, time.April, 14, 0, 0, 0, 0, time.UTC), AmountMinor: 500},
		},
	}
	raw, err := json.Marshal(initial)
	if err != nil {
		t.Fatalf("marshal initial ledger: %v", err)
	}
	f.Store.Write(t, "appkv", ledgerKey, string(raw))
	return f, ledgerKey
}
