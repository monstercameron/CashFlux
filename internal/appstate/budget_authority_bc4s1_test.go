// SPDX-License-Identifier: MIT

package appstate

import (
	"reflect"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/budgeting"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/workflow"
)

func bc4Budget(t *testing.T, a *App, id string) domain.Budget {
	t.Helper()
	for _, b := range a.Budgets() {
		if b.ID == id {
			return b
		}
	}
	t.Fatalf("budget %q missing", id)
	return domain.Budget{}
}

func bc4Cap(t *testing.T, a *App, id, date string, want int64) {
	t.Helper()
	in, err := a.BudgetViewInput(moneyDate(date))
	if err != nil {
		t.Fatal(err)
	}
	v := budgeting.EvaluateViewBudget(bc4Budget(t, a, id), in)
	if !v.Valid || v.Error != nil || v.Status.Limit.Amount != want {
		t.Fatalf("%s on %s: cap=%v valid=%v err=%v, want %d", id, date, v.Status.Limit, v.Valid, v.Error, want)
	}
}

func TestBC4LimitWriterInvariant(t *testing.T) {
	writers := map[string]func(*App, domain.Budget) error{
		"PutBudget-inline-enter-save-suggestion-track-raise": (*App).PutBudget,
		"PutBudgetAt-edit-topup-permanent":                   func(a *App, b domain.Budget) error { return a.PutBudgetAt(b, a.clock()) },
		"PutBudgetsAtomic-adjust-all-track":                  func(a *App, b domain.Budget) error { return a.PutBudgetsAtomic([]domain.Budget{b}) },
		"PutBudgetsAtomicAt":                                 func(a *App, b domain.Budget) error { return a.PutBudgetsAtomicAt([]domain.Budget{b}, a.clock()) },
		"price-creep":                                        func(a *App, _ domain.Budget) error { return a.RaiseBudgetForCreep("r", 11000) },
	}
	for name, write := range writers {
		t.Run(name, func(t *testing.T) {
			a := newApp(t, false)
			a.now = func() time.Time { return moneyDate("2026-09-19") }
			b := sharedBudget("b", "Food", "food", 30000)
			if err := a.PutBudget(b); err != nil {
				t.Fatal(err)
			}
			if err := a.PutRecurring(domain.Recurring{ID: "r", Label: "Food bill", CategoryID: "food", AccountID: "a", Amount: money.New(-1000, "USD"), Cadence: domain.CadenceMonthly, NextDue: moneyDate("2026-10-20")}); err != nil {
				t.Fatal(err)
			}
			a.now = func() time.Time { return moneyDate("2026-10-19") }
			b = bc4Budget(t, a, "b")
			b.Limit.Amount = 40000
			if err := write(a, b); err != nil {
				t.Fatal(err)
			}
			bc4Cap(t, a, "b", "2026-09-19", 30000)
			bc4Cap(t, a, "b", "2026-10-19", 40000)
			bc4Cap(t, a, "b", "2027-03-19", 40000)
		})
	}
}

func TestBC4PastPermanentEditReplacesLaterHistory(t *testing.T) {
	a := newApp(t, false)
	a.now = func() time.Time { return moneyDate("2026-10-19") }
	b := sharedBudget("b", "Food", "food", 60000)
	b.LimitHistory = map[string]int64{"2026-01-01": 50000, "2026-10-01": 60000, "2026-12-01": 70000}
	if err := a.store.PutBudget(b); err != nil {
		t.Fatal(err)
	}
	b.Limit.Amount = 66000
	if err := a.PutBudgetAt(b, moneyDate("2026-08-19")); err != nil {
		t.Fatal(err)
	}
	for date, want := range map[string]int64{"2026-07-19": 50000, "2026-08-19": 66000, "2026-10-19": 66000, "2027-01-19": 66000} {
		bc4Cap(t, a, "b", date, want)
	}
	want := map[string]int64{"2026-01-01": 50000, "2026-08-01": 66000}
	if got := bc4Budget(t, a, "b").LimitHistory; !reflect.DeepEqual(got, want) {
		t.Fatalf("history=%v, want %v", got, want)
	}
	if !reflect.DeepEqual(b.LimitHistory, map[string]int64{"2026-01-01": 50000, "2026-10-01": 60000, "2026-12-01": 70000}) {
		t.Fatal("mutated caller's history")
	}
}

func TestBC4PeriodChangeResetsBaseGridAndRetainsMoney(t *testing.T) {
	for _, from := range []domain.Period{domain.PeriodWeekly, domain.PeriodMonthly, domain.PeriodYearly} {
		for _, to := range []domain.Period{domain.PeriodWeekly, domain.PeriodMonthly, domain.PeriodYearly} {
			if from == to {
				continue
			}
			for _, mode := range []string{"simple", "rollover", "envelope", "envelope-rollover"} {
				t.Run(string(from)+"-"+string(to)+"-"+mode, func(t *testing.T) {
					a := newApp(t, false)
					if err := a.SetSettingKV("cashflux:prefs", `{"weekStart":"monday"}`); err != nil {
						t.Fatal(err)
					}
					a.now = func() time.Time { return moneyDate("2026-10-19") }
					b := sharedBudget("b", "Food", "food", 10000)
					b.Period = from
					b.Rollover = mode == "rollover" || mode == "envelope-rollover"
					if mode == "envelope" || mode == "envelope-rollover" {
						b.Methodology = "envelope"
					}
					b.RolloverStart = moneyDate("2026-01-01")
					b.LimitHistory = map[string]int64{"2026-01-01": 10000}
					oldStart, _ := budgeting.PeriodRangeAnchored(from, a.clock(), time.Monday, time.Time{})
					b.PeriodBoosts = map[string]int64{oldStart.Format(time.DateOnly): 90000}
					if err := a.store.PutBudget(b); err != nil {
						t.Fatal(err)
					}
					b.Period, b.Limit.Amount = to, 45000
					if err := a.PutBudgetAt(b, a.clock()); err != nil {
						t.Fatal(err)
					}
					got := bc4Budget(t, a, "b")
					start, _ := budgeting.PeriodRangeAnchored(to, a.clock(), time.Monday, time.Time{})
					if !got.RolloverStart.Equal(start) || !reflect.DeepEqual(got.LimitHistory, map[string]int64{start.Format(time.DateOnly): 45000}) || got.PeriodBoosts[start.Format(time.DateOnly)] != 90000 {
						t.Fatalf("grid not reset: %+v", got)
					}
					bc4Cap(t, a, "b", "2026-10-19", 135000)
				})
			}
		}
	}
}

func TestBC4HistoryRepairAndMetadataWrites(t *testing.T) {
	for _, repair := range []bool{false, true} {
		t.Run(map[bool]string{false: "metadata", true: "legacy-drift-repair"}[repair], func(t *testing.T) {
			a := newApp(t, false)
			a.now = func() time.Time { return moneyDate("2026-10-19") }
			b := sharedBudget("b", "Food", "food", 40000)
			b.LimitHistory = map[string]int64{"2026-09-01": 30000, "2026-10-01": 40000}
			if repair {
				delete(b.LimitHistory, "2026-10-01")
			}
			if err := a.store.PutBudget(b); err != nil {
				t.Fatal(err)
			}
			b.Notes = "A note"
			b.LimitHistory = map[string]int64{"2026-09-01": 1}
			if err := a.PutBudget(b); err != nil {
				t.Fatal(err)
			}
			bc4Cap(t, a, "b", "2026-09-19", 30000)
			bc4Cap(t, a, "b", "2026-10-19", 40000)
			got := bc4Budget(t, a, "b")
			if got.Notes != "A note" || len(got.LimitHistory) != 2 {
				t.Fatalf("budget=%+v", got)
			}
		})
	}
}

func TestBC4BudgetCurrencyChangeRefused(t *testing.T) {
	a := newApp(t, false)
	b := sharedBudget("b", "Food", "food", 30000)
	if err := a.PutBudget(b); err != nil {
		t.Fatal(err)
	}
	before := a.Budgets()
	b.Limit.Currency = "EUR"
	if err := a.PutBudget(b); err == nil {
		t.Fatal("currency reinterpretation accepted")
	}
	if !reflect.DeepEqual(a.Budgets(), before) {
		t.Fatal("rejected currency change persisted")
	}
}

func TestBC4PermanentEditBeforeOldestHistoryPreservesEarlierLimit(t *testing.T) {
	a := newApp(t, false)
	a.now = func() time.Time { return moneyDate("2026-10-19") }
	b := sharedBudget("b", "Food", "food", 30000)
	if err := a.PutBudget(b); err != nil {
		t.Fatal(err)
	}
	b.Limit.Amount = 40000
	if err := a.PutBudgetAt(b, moneyDate("2026-08-19")); err != nil {
		t.Fatal(err)
	}
	bc4Cap(t, a, "b", "2026-06-19", 30000)
	bc4Cap(t, a, "b", "2026-08-19", 40000)
	bc4Cap(t, a, "b", "2026-10-19", 40000)
}

func TestBC4BudgetWriteTriggerUsesPreparedHistory(t *testing.T) {
	a := newApp(t, false)
	a.now = func() time.Time { return moneyDate("2026-10-19") }
	b := sharedBudget("b", "Food", "food", 30000)
	if err := a.PutBudget(b); err != nil {
		t.Fatal(err)
	}
	if err := a.store.PutTransaction(domain.Transaction{ID: "t", CategoryID: "food", Date: a.clock(), Amount: money.New(-20000, "USD")}); err != nil {
		t.Fatal(err)
	}
	w := workflow.Workflow{ID: "w", Name: "Over", Enabled: true, Trigger: workflow.Trigger{Kind: workflow.TriggerBudgetExceeded}, Actions: []workflow.Action{{Kind: workflow.ActionNotify, Message: "Over"}}}
	if err := a.PutWorkflow(w); err != nil {
		t.Fatal(err)
	}
	b.Limit.Amount = 10000
	if err := a.PutBudget(b); err != nil {
		t.Fatal(err)
	}
	if got := len(a.WorkflowRuns()); got != 1 {
		t.Fatalf("new over-state runs=%d want 1", got)
	}
	b = bc4Budget(t, a, "b")
	b.Notes = "Metadata edit"
	if err := a.PutBudgetsAtomic([]domain.Budget{b}); err != nil {
		t.Fatal(err)
	}
	if got := len(a.WorkflowRuns()); got != 1 {
		t.Fatalf("unchanged over-state fired again: %d", got)
	}
}

func TestBC4PriceCreepKeepsBudgetCurrencyAndCadence(t *testing.T) {
	for _, tc := range []struct {
		name, recurringCurrency, budgetCurrency string
		period                                  domain.Period
		rates                                   map[string]float64
		want                                    int64
		fail                                    bool
	}{
		{"weekly", "USD", "USD", domain.PeriodWeekly, nil, 30300, false},
		{"foreign budget", "USD", "EUR", domain.PeriodMonthly, map[string]float64{"EUR": 2}, 30650, false},
		{"missing rate", "USD", "EUR", domain.PeriodMonthly, nil, 30000, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := newApp(t, false)
			a.now = func() time.Time { return moneyDate("2026-10-19") }
			settings := a.Settings()
			settings.BaseCurrency = "USD"
			settings.FXRates = tc.rates
			if err := a.PutSettings(settings); err != nil {
				t.Fatal(err)
			}
			b := sharedBudget("b", "Food", "food", 30000)
			b.Period = tc.period
			b.Limit.Currency = tc.budgetCurrency
			if err := a.PutBudgetAt(b, moneyDate("2026-09-19")); err != nil {
				t.Fatal(err)
			}
			r := domain.Recurring{ID: "r", Label: "Bill", AccountID: "a", CategoryID: "food", Amount: money.New(-1000, tc.recurringCurrency), Cadence: domain.CadenceMonthly, NextDue: a.clock()}
			if err := a.PutRecurring(r); err != nil {
				t.Fatal(err)
			}
			if err := a.RaiseBudgetForCreep("r", 2300); (err != nil) != tc.fail {
				t.Fatalf("err=%v fail=%v", err, tc.fail)
			}
			got := bc4Budget(t, a, "b")
			if got.Limit != money.New(tc.want, tc.budgetCurrency) {
				t.Fatalf("limit=%v want %d %s", got.Limit, tc.want, tc.budgetCurrency)
			}
			if !tc.fail {
				bc4Cap(t, a, "b", "2026-10-19", tc.want)
				bc4Cap(t, a, "b", "2026-09-19", 30000)
			}
		})
	}
}
