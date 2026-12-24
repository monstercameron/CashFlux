// SPDX-License-Identifier: MIT

package engineenv

import (
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/recurringview"
)

func TestAddRecurringVars(t *testing.T) {
	now := time.Date(2026, 7, 15, 12, 0, 0, 0, time.UTC)
	recs := []domain.Recurring{
		{ID: "r1", Label: "Paycheck", Amount: money.New(200000, "USD"), Cadence: domain.CadenceBiweekly, NextDue: now},
		{ID: "r2", Label: "Gym membership", Amount: money.New(-5000, "USD"), Cadence: domain.CadenceMonthly, NextDue: now},
	}
	vars := Vars(Data{Recurring: recs, Rates: currency.Rates{Base: "USD"}, Now: now})

	// Biweekly $2,000 → monthly equivalent per domain.MonthlyEquivalent (26/12 pay periods).
	wantIn := float64(recs[0].MonthlyEquivalent()) / 100
	if got := vars["recurring_monthly_in"]; got != wantIn {
		t.Errorf("recurring_monthly_in = %v, want %v", got, wantIn)
	}
	if got := vars["recurring_monthly_out"]; got != 50 {
		t.Errorf("recurring_monthly_out = %v, want 50", got)
	}
	if got := vars["recurring_monthly_net"]; got != wantIn-50 {
		t.Errorf("recurring_monthly_net = %v, want %v", got, wantIn-50)
	}
	if got := vars["recurring_count"]; got != 2 {
		t.Errorf("recurring_count = %v, want 2", got)
	}
	// Per-flow identity: the gym flow is addressable by its slug.
	if got := vars["recurring_gym_membership_monthly"]; got != -50 {
		t.Errorf("recurring_gym_membership_monthly = %v, want -50", got)
	}
	if got := vars["recurring_gym_membership_amount"]; got != -50 {
		t.Errorf("recurring_gym_membership_amount = %v, want -50", got)
	}
}

// A gym that is paused and a magazine that was cancelled cost nothing now, so no total counts them. Each
// still tells what it costs when it runs.
func TestRecurringVarsLeaveOutWhatDoesNotRun(t *testing.T) {
	now := time.Date(2026, 7, 15, 12, 0, 0, 0, time.UTC)
	item := func(id string, amount int64) domain.Recurring {
		return domain.Recurring{ID: id, Label: id, Amount: money.New(amount, "USD"), Cadence: domain.CadenceMonthly, NextDue: now}
	}
	gym, magazine, side := item("gym", -5000), item("magazine", -1200), item("side job", 30000)
	gym.Paused, side.Paused, magazine.CancelledOn = true, true, now.AddDate(0, 0, -3)
	vars := Vars(Data{
		Recurring: []domain.Recurring{item("salary", 200000), item("rent", -90000), gym, magazine, side}, Rates: currency.Rates{Base: "USD"}, Now: now,
	})
	for name, want := range map[string]float64{
		"recurring_monthly_in": 2000, "recurring_monthly_out": 900, "recurring_monthly_net": 1100, "recurring_count": 2,
		"recurring_gym_monthly": -50, "recurring_magazine_amount": -12,
	} {
		if got, ok := vars[name]; !ok || got != want {
			t.Errorf("%s = %v (%v), want %v", name, got, ok, want)
		}
	}
}

func TestRecurringVarBasesCollision(t *testing.T) {
	bases := RecurringVarBases([]domain.Recurring{{Label: "Rent"}, {Label: "Rent"}})
	if len(bases) != 2 || bases[0].Prefix != "recurring_rent_" || bases[1].Prefix != "recurring_rent_2_" {
		t.Errorf("collision handling wrong: %+v", bases)
	}
}

func TestRecurringVarsMatchBillsPageRoundingAndMissingFX533(t *testing.T) {
	now := time.Date(2026, 12, 24, 12, 0, 0, 0, time.UTC)
	rates := currency.Rates{Base: "USD", Rates: currency.Quotes(map[string]float64{"EUR": 1.25})}

	// Three $20/quarter + $5/day + €16/quarter ($20 USD/quarter) + paused $50/mo.
	// Exact yearly out = 3*8000 + 182500 + 8000 = 214500 ($2,145.00/yr) -> $178.75/mo
	// (rounding each first gives 3*667 + 15208 + 667 = 17876 = $178.76/mo!).
	recs := []domain.Recurring{
		{ID: "q1", Label: "Water", Amount: money.New(-2000, "USD"), Cadence: domain.CadenceQuarterly, NextDue: now},
		{ID: "q2", Label: "Trash", Amount: money.New(-2000, "USD"), Cadence: domain.CadenceQuarterly, NextDue: now},
		{ID: "q3", Label: "Sewer", Amount: money.New(-2000, "USD"), Cadence: domain.CadenceQuarterly, NextDue: now},
		{ID: "d1", Label: "Coffee", Amount: money.New(-500, "USD"), Cadence: domain.CadenceDaily, NextDue: now},
		{ID: "eur", Label: "Euro Q", Amount: money.New(-1600, "EUR"), Cadence: domain.CadenceQuarterly, NextDue: now},
		{ID: "paused", Label: "Paused", Amount: money.New(-5000, "USD"), Cadence: domain.CadenceMonthly, NextDue: now, Paused: true},
	}
	vars := Vars(Data{Recurring: recs, Rates: rates, Now: now})
	billsModel := recurringview.Build(recs, now, "USD", rates)
	if !billsModel.MonthlyAvailable || billsModel.MonthlyOut != 17875 {
		t.Fatalf("billsModel.MonthlyOut = %d (avail=%v), want 17875", billsModel.MonthlyOut, billsModel.MonthlyAvailable)
	}
	if got := vars["recurring_monthly_out"]; got != float64(billsModel.MonthlyOut)/100 {
		t.Fatalf("recurring_monthly_out = %v, want %v (match Bills page)", got, float64(billsModel.MonthlyOut)/100)
	}
	if got := vars["recurring_monthly_net"]; got != float64(billsModel.MonthlyNet)/100 {
		t.Fatalf("recurring_monthly_net = %v, want %v", got, float64(billsModel.MonthlyNet)/100)
	}
	if got := vars["recurring_coffee_monthly"]; got != -152.08 {
		t.Fatalf("recurring_coffee_monthly = %v, want -152.08", got)
	}
	if got := vars["recurring_water_monthly"]; got != -6.67 {
		t.Fatalf("recurring_water_monthly = %v, want -6.67", got)
	}
	if got := vars["recurring_euro_q_monthly"]; got != -6.67 {
		t.Fatalf("recurring_euro_q_monthly = %v, want -6.67", got)
	}

	// Single $20/quarter + single $5/day.
	pair := []domain.Recurring{
		{ID: "q", Label: "Q", Amount: money.New(-2000, "USD"), Cadence: domain.CadenceQuarterly, NextDue: now},
		{ID: "d", Label: "D", Amount: money.New(-500, "USD"), Cadence: domain.CadenceDaily, NextDue: now},
	}
	pairVars := Vars(Data{Recurring: pair, Rates: rates, Now: now})
	if got := pairVars["recurring_monthly_out"]; got != 158.75 {
		t.Fatalf("pair recurring_monthly_out = %v, want 158.75", got)
	}

	// Missing rate omits recurring_monthly_out and recurring_monthly_net instead of guessing.
	withMissing := append(append([]domain.Recurring(nil), recs...),
		domain.Recurring{ID: "gbp", Label: "UK", Amount: money.New(-1000, "GBP"), Cadence: domain.CadenceMonthly, NextDue: now})
	missVars := Vars(Data{Recurring: withMissing, Rates: rates, Now: now})
	if _, ok := missVars["recurring_monthly_out"]; ok {
		t.Fatalf("recurring_monthly_out should be omitted with missing GBP rate, got %v", missVars["recurring_monthly_out"])
	}
	if _, ok := missVars["recurring_monthly_net"]; ok {
		t.Fatalf("recurring_monthly_net should be omitted with missing GBP rate, got %v", missVars["recurring_monthly_net"])
	}
}
