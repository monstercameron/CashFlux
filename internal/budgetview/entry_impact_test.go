// SPDX-License-Identifier: MIT

package budgetview

import (
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/budgeting"
	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
)

func TestPreviewEntryBudgetImpact152_153_154(t *testing.T) {
	now := time.Date(2026, 7, 1, 12, 0, 0, 0, time.UTC)
	cats := []domain.Category{
		{ID: "groc", Name: "Groceries"},
		{ID: "din", Name: "Dining"},
	}

	// #152: Rollover budget with carried shortfall ($450 base, -$244.80 carried shortfall -> $205.20 effective, $242.50 already spent -> $37.30 over).
	// Adding $10 must preview $47.30 over, NOT $197.50 left!
	bRoll := domain.Budget{
		ID: "b-groc", Name: "Groceries", CategoryID: "groc", Period: domain.PeriodMonthly,
		Limit: money.New(45000, "USD"), Rollover: true,
		RolloverStart: time.Date(2026, 6, 1, 0, 0, 0, 0, time.UTC),
	}
	txnsRoll := []domain.Transaction{
		{ID: "t-jun", Date: time.Date(2026, 6, 10, 0, 0, 0, 0, time.UTC), CategoryID: "groc", Amount: money.New(-69480, "USD")}, // $244.80 overspent in June
		{ID: "t-jul", Date: time.Date(2026, 7, 1, 0, 0, 0, 0, time.UTC), CategoryID: "groc", Amount: money.New(-24250, "USD")},
	}
	got152 := PreviewEntryBudgetImpact(EntryBudgetImpactInput{
		Budgets:     []domain.Budget{bRoll},
		Categories:  cats,
		Ledger:      budgeting.NewNettedLedger(txnsRoll),
		Rates:       currency.Rates{Base: "USD"},
		Base:        "USD",
		CategoryID:  "groc",
		EntryAmount: money.New(1000, "USD"),
		EntryDate:   time.Date(2026, 7, 1, 0, 0, 0, 0, time.UTC),
		Now:         now,
	})
	if !got152.Found || !got152.Over || got152.LeaveMinor != -4730 {
		t.Fatalf("#152 rollover preview = %+v, want Over=true LeaveMinor=-4730", got152)
	}

	// #153: EUR entry (€100 at 1 EUR = 1.08 USD) against $300 USD Dining budget -> leaves $192.00 (not $200.00).
	bDin := domain.Budget{ID: "b-din", Name: "Dining", CategoryID: "din", Period: domain.PeriodMonthly, Limit: money.New(30000, "USD")}
	ratesEUR := currency.Rates{Base: "USD", Rates: currency.Quotes(map[string]float64{"EUR": 1.08})}
	got153 := PreviewEntryBudgetImpact(EntryBudgetImpactInput{
		Budgets:     []domain.Budget{bDin},
		Categories:  cats,
		Ledger:      budgeting.NewNettedLedger([]domain.Transaction(nil)),
		Rates:       ratesEUR,
		Base:        "USD",
		CategoryID:  "din",
		EntryAmount: money.New(10000, "EUR"),
		EntryDate:   now,
		Now:         now,
	})
	if !got153.Found || got153.Over || got153.LeaveMinor != 19200 {
		t.Fatalf("#153 EUR preview = %+v, want LeaveMinor=19200", got153)
	}

	// Missing FX rate must report Unavailable instead of pretending parity.
	gotMissingFX := PreviewEntryBudgetImpact(EntryBudgetImpactInput{
		Budgets:     []domain.Budget{bDin},
		Categories:  cats,
		Ledger:      budgeting.NewNettedLedger([]domain.Transaction(nil)),
		Rates:       currency.Rates{Base: "USD"},
		Base:        "USD",
		CategoryID:  "din",
		EntryAmount: money.New(10000, "EUR"),
		EntryDate:   now,
		Now:         now,
	})
	if !gotMissingFX.Found || !gotMissingFX.Unavailable {
		t.Fatalf("#153 missing FX = %+v, want Unavailable=true", gotMissingFX)
	}

	// #154: Backdating a $10 Dining expense from July 1 to June 28 evaluates June ($721.71 already spent vs $300 -> $431.71 over) and names June 2026.
	txnsBack := []domain.Transaction{
		{ID: "t-jun-din", Date: time.Date(2026, 6, 15, 0, 0, 0, 0, time.UTC), CategoryID: "din", Amount: money.New(-72171, "USD")},
	}
	got154 := PreviewEntryBudgetImpact(EntryBudgetImpactInput{
		Budgets:     []domain.Budget{bDin},
		Categories:  cats,
		Ledger:      budgeting.NewNettedLedger(txnsBack),
		Rates:       currency.Rates{Base: "USD"},
		Base:        "USD",
		CategoryID:  "din",
		EntryAmount: money.New(1000, "USD"),
		EntryDate:   time.Date(2026, 6, 28, 0, 0, 0, 0, time.UTC),
		Now:         now,
	})
	if !got154.Found || !got154.Over || got154.LeaveMinor != -43171 || got154.PeriodLabel != "June 2026" {
		t.Fatalf("#154 backdated preview = %+v, want Over=true LeaveMinor=-43171 PeriodLabel='June 2026'", got154)
	}
}
