// SPDX-License-Identifier: MIT

package recurringview

import (
	"slices"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
)

func TestIssue533MonthlyTotalsExcludePausedAndNameMissingCurrencies(t *testing.T) {
	now := time.Date(2026, 12, 24, 12, 0, 0, 0, time.UTC)
	later := now.AddDate(0, 2, 0)

	t.Run("paused and cancelled bills excluded from totals and shares", func(t *testing.T) {
		flows := []domain.Recurring{
			{ID: "rent", Label: "Rent", Amount: money.New(-10000, "USD"), Cadence: domain.CadenceMonthly, NextDue: later},
			{ID: "paused", Label: "Paused gym", Amount: money.New(-5000, "USD"), Cadence: domain.CadenceMonthly, NextDue: later, Paused: true},
			{ID: "cancelled", Label: "Old app", Amount: money.New(-2000, "USD"), Cadence: domain.CadenceMonthly, NextDue: later, CancelledOn: now.AddDate(0, 0, -10)},
			{ID: "paused-eur", Label: "Paused euro", Amount: money.New(-3000, "EUR"), Cadence: domain.CadenceMonthly, NextDue: later, Paused: true},
		}
		m := Build(flows, now, "USD", currency.Rates{Base: "USD"})
		if !m.MonthlyAvailable || m.MonthlyOut != 10000 || m.MonthlyNet != -10000 {
			t.Fatalf("monthly totals = avail:%v out:%d net:%d missing:%v, want avail:true out:10000 net:-10000",
				m.MonthlyAvailable, m.MonthlyOut, m.MonthlyNet, m.MonthlyMissing)
		}
		if len(m.MonthlyMissing) != 0 {
			t.Fatalf("paused flow without FX should not pollute MonthlyMissing: %v", m.MonthlyMissing)
		}
		for _, f := range m.Flows {
			switch f.Recurring.ID {
			case "rent":
				if !f.ShareAvailable || f.SharePercent != 100 {
					t.Fatalf("active rent share = avail:%v pct:%v, want true 100", f.ShareAvailable, f.SharePercent)
				}
			case "paused", "cancelled":
				if f.ShareAvailable {
					t.Fatalf("inactive flow %s should not carry a share: %+v", f.Recurring.ID, f)
				}
			}
		}
		seg, err := SummarizeSegment("bills", m.Flows)
		if err != nil || seg.Monthly != 10000 || seg.Annual != 120000 {
			t.Fatalf("SummarizeSegment = %+v, err=%v; want monthly:10000 annual:120000", seg, err)
		}
	})

	t.Run("quarterly and daily round once from exact yearly totals", func(t *testing.T) {
		flows := []domain.Recurring{
			{ID: "q1", Amount: money.New(-2000, "USD"), Cadence: domain.CadenceQuarterly, NextDue: later},
		}
		m := Build(flows, now, "USD", currency.Rates{Base: "USD"})
		if !m.MonthlyAvailable || m.MonthlyOut != 667 {
			t.Fatalf("one $20/quarter = out:%d, want 667", m.MonthlyOut)
		}
		seg, err := SummarizeSegment("bills", m.Flows)
		if err != nil || seg.Monthly != 667 || seg.Annual != 8000 {
			t.Fatalf("one $20/quarter segment = %+v err=%v, want monthly:667 annual:8000", seg, err)
		}

		three := []domain.Recurring{
			{ID: "q1", Amount: money.New(-2000, "USD"), Cadence: domain.CadenceQuarterly, NextDue: later},
			{ID: "q2", Amount: money.New(-2000, "USD"), Cadence: domain.CadenceQuarterly, NextDue: later},
			{ID: "q3", Amount: money.New(-2000, "USD"), Cadence: domain.CadenceQuarterly, NextDue: later},
		}
		m3 := Build(three, now, "USD", currency.Rates{Base: "USD"})
		if !m3.MonthlyAvailable || m3.MonthlyOut != 2000 {
			t.Fatalf("three $20/quarter = out:%d, want 2000 ($240/yr / 12)", m3.MonthlyOut)
		}
		seg3, err := SummarizeSegment("bills", m3.Flows)
		if err != nil || seg3.Monthly != 2000 || seg3.Annual != 24000 {
			t.Fatalf("three $20/quarter segment = %+v err=%v, want monthly:2000 annual:24000", seg3, err)
		}

		daily := Build([]domain.Recurring{
			{ID: "d1", Amount: money.New(-500, "USD"), Cadence: domain.CadenceDaily, NextDue: later},
		}, now, "USD", currency.Rates{Base: "USD"})
		if !daily.MonthlyAvailable || daily.MonthlyOut != 15208 {
			t.Fatalf("$5/day = out:%d, want 15208 ($1,825/yr / 12)", daily.MonthlyOut)
		}
		segD, err := SummarizeSegment("bills", daily.Flows)
		if err != nil || segD.Monthly != 15208 || segD.Annual != 182500 {
			t.Fatalf("$5/day segment = %+v err=%v, want monthly:15208 annual:182500", segD, err)
		}
	})

	t.Run("missing exchange rate names the currency", func(t *testing.T) {
		flows := []domain.Recurring{
			{ID: "usd", Amount: money.New(-1000, "USD"), Cadence: domain.CadenceMonthly, NextDue: now},
			{ID: "eur", Amount: money.New(-2000, "EUR"), Cadence: domain.CadenceMonthly, NextDue: now},
			{ID: "jpy", Amount: money.New(-500, "JPY"), Cadence: domain.CadenceMonthly, NextDue: now},
			{ID: "eur2", Amount: money.New(-3000, "EUR"), Cadence: domain.CadenceMonthly, NextDue: now},
		}
		m := Build(flows, now, "USD", currency.Rates{Base: "USD"})
		want := []string{"EUR", "JPY"}
		if m.MonthlyAvailable || !slices.Equal(m.MonthlyMissing, want) {
			t.Fatalf("MonthlyMissing = %v (avail=%v), want %v", m.MonthlyMissing, m.MonthlyAvailable, want)
		}
		if m.UpcomingTotalsAvailable || !slices.Equal(m.UpcomingMissing, want) {
			t.Fatalf("UpcomingMissing = %v (avail=%v), want %v", m.UpcomingMissing, m.UpcomingTotalsAvailable, want)
		}
	})
}
