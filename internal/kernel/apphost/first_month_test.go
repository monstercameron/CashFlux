// SPDX-License-Identifier: MIT

package apphost

import (
	"fmt"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/assistant"
	"github.com/monstercameron/CashFlux/internal/kernel/budgets"
	"github.com/monstercameron/CashFlux/internal/kernel/dashboard"
	"github.com/monstercameron/CashFlux/internal/kernel/goals"
	"github.com/monstercameron/CashFlux/internal/kernel/planning"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/widgetcfg"
)

// firstMonth opens a household that began to write things down on a day. In every month since it earns 3,000
// dollars on the 25th and pays 200 for food on the 2nd, the 9th, the 16th and the 23rd.
func firstMonth(t *testing.T, began, now time.Time) *Host {
	t.Helper()
	h, _, _ := openLoanApp(t, func() time.Time { return now }, []domain.Account{{ID: "checking", Name: "Checking", OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared,
		Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "USD", OpeningBalance: money.New(8000_00, "USD")}}, nil, nil)
	edited(t, h.Kernel, func(tx *kernel.Tx) error {
		for _, c := range []domain.Category{{ID: "salary", Name: "Salary", Kind: domain.KindIncome}, {ID: "food", Name: "Food", Kind: domain.KindExpense, CategoryClass: domain.ClassFixed}} {
			if err := kernel.Put(tx, kernel.Categories, c); err != nil {
				return err
			}
		}
		if err := kernel.Put(tx, kernel.Budgets, domain.Budget{ID: "food", Name: "Food", CategoryID: "food", Period: domain.PeriodMonthly, Limit: money.New(900_00, "USD"),
			Scope: domain.ScopeShared, OwnerID: domain.GroupOwnerID, EffectiveFrom: utcOn(2026, 1, 1)}); err != nil {
			return err
		}
		enter := func(day time.Time, category string, minor int64) error {
			if day.Before(began) || day.After(now) {
				return nil
			}
			return kernel.Put(tx, kernel.Transactions, domain.Transaction{ID: category + day.Format("0102"), AccountID: "checking", CategoryID: category, Date: day,
				Desc: category, Payee: category, Amount: money.New(minor, "USD")})
		}
		if err := enter(began, "food", -1_00); err != nil {
			return err
		}
		for month := dateutil.MonthStart(began); !month.After(now); month = dateutil.AddMonths(month, 1) {
			for _, day := range []int{1, 8, 15, 22} {
				if err := enter(month.AddDate(0, 0, day), "food", -200_00); err != nil {
					return err
				}
			}
			if err := enter(month.AddDate(0, 0, 24), "salary", 3000_00); err != nil {
				return err
			}
		}
		return nil
	})
	answered(h.Budgets.SetIncome(t.Context(), budgets.Income{Kind: budgets.AllIncome, Months: 6}))(t)
	return h
}

// aMonth is what the pages say that a month brings and costs, in whole dollars. What they do not know is not in it.
func aMonth(t *testing.T, h *Host) map[string]int64 {
	t.Helper()
	ctx, out := t.Context(), map[string]int64{}
	usual := answered(h.Budgets.Usual(ctx, budgets.UsualAsk{CategoryIDs: []string{"food"}, Period: budgets.Monthly}))(t)
	if usual != nil {
		out["Budgets: usual amount"] = usual.Amount / 100
	}
	if why := answered(h.Budgets.Why(ctx, "food", time.Time{}))(t); why.EarlierAverage != nil {
		out["Budgets: average of the earlier months"] = why.EarlierAverage.Amount / 100
	}
	page := answered(h.Budgets.Page(ctx, budgets.View{}))(t)
	if page.Opening.Months > 0 {
		out["Budgets: income"] = page.Income.Amount.Amount / 100
	} else if !page.Income.Amount.IsZero() {
		t.Errorf("Budgets counts on %v of no month", page.Income.Amount)
	}
	if buy := answered(h.Planning.Purchase(ctx, planning.PurchaseTry{Price: "5"}))(t); buy.Pace != nil {
		out["Planning: income"], out["Planning: spending"] = buy.Pace.Income.Amount/100, (buy.Pace.Income.Amount-buy.Pace.Before.Amount)/100
	}
	target := money.New(6000_00, "USD")
	trial := goals.Draft{ID: "try", Name: "Emergency", Measure: goals.Money, Currency: "USD", Target: &target, Idea: goals.IdeaEmergency}
	if basics := answered(h.Goals.Outcome(ctx, goals.OutcomeAsk{Draft: &trial}))(t).Basics; basics != nil {
		out["Goals: bills and food"] = basics.Month.Amount / 100
	}
	for _, name := range []string{"typical_income", "typical_spending", "essential_monthly", "report_burn"} {
		if check := answered(h.Studio.Check(ctx, name))(t); check.Value != nil {
			out["Studio: "+name] = check.Value.Money.Amount / 100
		}
	}
	for _, name := range []string{"cash_runway_days", "assistant_highlights", "report_runway_months"} {
		if check := answered(h.Studio.Check(ctx, name))(t); check.Value != nil {
			out["Studio: "+name] = check.Value.Hundredths / 100
		}
	}
	return out
}

// Half a month of records says neither what a month brings nor what it costs. Every page takes the months that
// the records have from their first day on, and says nothing before there is one.
func TestNoPageCountsTheMonthInWhichTheRecordsBegan(t *testing.T) {
	const earns, costs = 3000, 800
	for _, tt := range []struct {
		name       string
		began, now time.Time
		known      bool
	}{
		{"half of April, May and June", utcOn(2026, 4, 20), utcOn(2026, 7, 12), true},
		{"half of May, and June", utcOn(2026, 5, 20), utcOn(2026, 7, 12), true},
		{"half of June", utcOn(2026, 6, 20), utcOn(2026, 7, 12), false},
		{"July only", utcOn(2026, 7, 1), utcOn(2026, 7, 12), false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			h := firstMonth(t, tt.began, tt.now)
			got := aMonth(t, h)
			if !tt.known {
				if len(got) > 0 {
					t.Errorf("without a whole month the pages say %v", got)
				}
				return
			}
			left := got["Studio: cash_runway_days"]
			for _, name := range []string{"Studio: cash_runway_days", "Studio: report_runway_months", "Studio: assistant_highlights"} {
				delete(got, name)
			}
			if left == 0 {
				t.Error("nothing says how long the cash lasts")
			}
			want := map[string]int64{"Budgets: income": earns, "Planning: income": earns, "Studio: typical_income": earns}
			for _, name := range []string{"Budgets: usual amount", "Budgets: average of the earlier months", "Planning: spending", "Goals: bills and food",
				"Studio: typical_spending", "Studio: essential_monthly", "Studio: report_burn"} {
				want[name] = costs
			}
			if fmt.Sprint(got) != fmt.Sprint(want) {
				t.Errorf("the pages say\n%v, want\n%v", got, want)
			}
		})
	}
}

// What was spent by this day is compared with the month before only when the records have all of that month, by
// the assistant and in Studio as on Home.
func TestAMonthIsComparedOnlyWithAWholeOne(t *testing.T) {
	for began, want := range map[time.Time]bool{utcOn(2026, 5, 31): true, utcOn(2026, 6, 2): false} { // 31 days before July began on May 31
		h := firstMonth(t, began, utcOn(2026, 7, 12))
		says := answered(h.Assistant.Insights(t.Context()))(t).Month
		home := answered(h.Dashboard.Page(t.Context(), dashboard.View{Tiles: map[string]widgetcfg.Config{dashboard.TileMonth: nil}}))(t).Tiles
		if got := says.Compared != assistant.NotCompared; got != want || home.Month == nil || (home.Month.Compared != dashboard.NotCompared) != want {
			t.Errorf("records from %s: the assistant compares %v, Home %+v, want %v", began.Format("Jan 2"), got, home.Month, want)
		}
		for _, name := range []string{"assistant_spend_pace_delta", "report_spend_delta_pct"} {
			if check := answered(h.Studio.Check(t.Context(), name))(t); (check.Value != nil) != want {
				t.Errorf("records from %s: Studio has %s = %+v, want %v", began.Format("Jan 2"), name, check.Value, want)
			}
		}
	}
}
