// SPDX-License-Identifier: MIT

package kernelread_test

import (
	"errors"
	"fmt"
	"testing"

	"github.com/monstercameron/CashFlux/internal/bills"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/figures"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/kernelread"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/txncontext"
	"github.com/monstercameron/CashFlux/internal/workflow"
)

// complete is a household that also has what other pages keep: pools, groups, plans, events and the
// settings of planning, allocation, bills and the smart features.
func complete(t *testing.T) *kerneltest.Fixture {
	f := seeded(t)
	f.Store.Write(t, "appkv", "cashflux:invest:pools", `[{"id":"p","name":"Safe","accountIds":["euro"]}]`)
	f.Store.Write(t, "appkv", "cashflux:planning:config", `{"runwayBufferMinor":100000,"runwayDays":0,"forecastMonths":24}`)
	f.Store.Write(t, "appkv", "cashflux:allocate:config", `{"amountMinor":30000,"reserveMinor":10000,"maxPerMinor":-5}`)
	f.Store.Write(t, "appkv", bills.PlanKey, `{"payFrequency":"weekly","minKeepMinor":2000}`)
	f.Store.Write(t, "settingskv", "cashflux:smart-settings", "null")
	kerneltest.Seed(t, f, kernel.Members, domain.Member{ID: "ann", Name: "Ann"})
	kerneltest.Seed(t, f, kernel.AccountGroups, domain.AccountGroup{ID: "g", Name: "Ours", AccountIDs: []string{"euro"}})
	kerneltest.Seed(t, f, kernel.Plans, domain.Plan{ID: "p", Name: "New car", HorizonMonths: 12, StartBalance: -500})
	kerneltest.Seed(t, f, kernel.Events, domain.Event{ID: "e", Name: "Summer", Start: day(1)})
	kerneltest.Seed(t, f, kernel.TxnLinks,
		domain.TxnLink{ID: "e1", Kind: domain.TxnLinkEventTxn, EventID: "e", TxnIDs: []string{"sunday"}},
		domain.TxnLink{ID: "e2", Kind: domain.TxnLinkEventTxn, EventID: "e", TxnIDs: []string{"sunday"}})
	kerneltest.Seed(t, f, kernel.Transactions, domain.Transaction{ID: "pay", AccountID: "euro", Date: day(2), Amount: money.New(80_000, "EUR")})
	return f
}

// TestConditionsKnowEveryFigure checks that whatever the check of a formula accepts has a value when
// a condition runs. A condition about a plan passed the check and failed at every run, and one about
// the settings of planning compared with 0 (#634).
func TestConditionsKnowEveryFigure(t *testing.T) {
	f := complete(t)
	all := read(t, f, func(r kernel.Reader) (*figures.Household, error) {
		return kernelread.Figures(r, figures.MonthOf(kerneltest.Now), "")
	})
	conditions := read(t, f, func(r kernel.Reader) (txncontext.Dataset, error) { return kernelread.Conditions(r, kerneltest.Now) })
	for name := range all.BuiltIn {
		_, unknown := all.Value(name)
		if _, known := conditions.Vars[name]; known != (unknown == nil) {
			t.Errorf("%s: a run knows it: %v, the check says %v", name, known, unknown)
		}
	}
	for condition, want := range map[string]bool{
		"plan_new_car_end < 0": true, "liquid_cash < runway_buffer": true, "runway_buffer == 1000": true, "runway_days == 60": true,
		"forecast_horizon == 24": true, "alloc_allocatable == 200": true, "alloc_max_per == 0": true, "event_summer_count == 1": true,
		"pool_safe_value == 791": true, "group_ours_total == 791": true, "smart_free_on > 0": true, "budget_food_spent == 3": true,
	} {
		if got, err := workflow.Eval(condition, workflow.Context{Vars: conditions.Vars}); err != nil || got != want {
			t.Errorf("%s = %v, %v, want %v", condition, got, err, want)
		}
	}
}

// Formulas of earlier versions count the smart features that are on. The numbers are those of the settings that were
// saved then: 86 free features, of which 10 have no rule, and 31 that ask a model and are off until somebody wants them.
func TestFormulasStillCountTheSmartFeatures(t *testing.T) {
	for saved, want := range map[string]string{
		`null`: "76 0 76",
		`{"version":1,"explicitOff":{"SMART-A1":true,"SMART-DIGEST":true}}`:                                 "75 0 75",
		`{"version":1,"explicitOff":{"SMART-A1":true},"enabled":{"SMART-EXPLAIN":true,"SMART-QUOTE":true}}`: "75 2 77",
	} {
		f := complete(t)
		f.Store.Write(t, "settingskv", "cashflux:smart-settings", saved)
		conditions := read(t, f, func(r kernel.Reader) (txncontext.Dataset, error) { return kernelread.Conditions(r, kerneltest.Now) })
		v := conditions.Vars
		if got := fmt.Sprint(v["smart_free_on"], v["smart_ai_on"], v["smart_features_on"]); got != want {
			t.Errorf("%s: %s, want %s", saved, got, want)
		}
	}
}

func TestFiguresOfAMember(t *testing.T) {
	f := complete(t)
	of := func(member string) (*figures.Household, error) {
		return kernel.Query(t.Context(), f.Kernel, func(r kernel.Reader) (*figures.Household, error) {
			return kernelread.Figures(r, figures.MonthOf(kerneltest.Now), member)
		})
	}
	if h, err := of("ann"); err != nil {
		t.Error(err)
	} else if v, err := h.Value("accounts"); err != nil || v.String() != "0" {
		t.Errorf("a member without accounts has %v, %v", v, err)
	}
	if _, err := of("nobody"); !errors.Is(err, kernel.ErrNotFound) {
		t.Errorf("a member who does not exist: %v", err)
	}
}

// TestDamagedSettingsAreNoZero checks that a setting which cannot be read stops the calculation.
func TestDamagedSettingsAreNoZero(t *testing.T) {
	for _, c := range []struct{ table, key string }{
		{"appkv", "cashflux:invest:pools"}, {"appkv", "cashflux:planning:config"}, {"appkv", bills.PlanKey}, {"settingskv", "cashflux:smart-settings"}, {"settingskv", kernelread.PreferencesKey},
	} {
		f := complete(t)
		f.Store.Write(t, c.table, c.key, "[{")
		if _, err := kernel.Query(t.Context(), f.Kernel, func(r kernel.Reader) (*figures.Household, error) {
			return kernelread.Figures(r, figures.MonthOf(kerneltest.Now), "")
		}); err == nil {
			t.Errorf("%s was read as if nothing was wrong", c.key)
		}
	}
}

// TestFiguresLeaveOutPaidBills checks that a bill which was marked as paid is no longer due, neither
// in a tile nor in a condition.
func TestFiguresLeaveOutPaidBills(t *testing.T) {
	f := seeded(t)
	kerneltest.Seed(t, f, kernel.Recurring, domain.Recurring{ID: "power", Label: "Power", Amount: money.New(-4_000, "EUR"), Cadence: domain.CadenceMonthly, NextDue: day(28)})
	due := func() (string, float64) {
		h := read(t, f, func(r kernel.Reader) (*figures.Household, error) {
			return kernelread.Figures(r, figures.MonthOf(kerneltest.Now), "")
		})
		v, err := h.Value("bills_due")
		if err != nil {
			t.Fatal(err)
		}
		conditions := read(t, f, func(r kernel.Reader) (txncontext.Dataset, error) { return kernelread.Conditions(r, kerneltest.Now) })
		return v.String(), conditions.Vars["bills_due"]
	}
	if tile, condition := due(); tile != "40" || condition != 40 {
		t.Errorf("before it is paid %s and %v are due, want 40", tile, condition)
	}
	f.Store.Write(t, "appkv", bills.PaidKey, `{"recurring:power|2026-03-28":1}`)
	if tile, condition := due(); tile != "0" || condition != 0 {
		t.Errorf("after it is paid %s and %v are due", tile, condition)
	}
	f.Unreadable("a damaged list is not the same as nothing paid")
	f.Store.Write(t, "appkv", bills.PaidKey, "{")
	if _, err := kernel.Query(t.Context(), f.Kernel, func(r kernel.Reader) (figures.Records, error) { return kernelread.Records(r, kerneltest.Now) }); err == nil {
		t.Error("a damaged list was read as if nothing was paid")
	}
}

// A transfer that somebody decided on is not money to spend any more, as on Home (#584).
func TestFiguresLeaveOutPlannedTransfers(t *testing.T) {
	f := complete(t)
	toSpend := func() float64 {
		return read(t, f, func(r kernel.Reader) (txncontext.Dataset, error) { return kernelread.Conditions(r, kerneltest.Now) }).Vars["safe_to_spend"]
	}
	kerneltest.Seed(t, f, kernel.Accounts, domain.Account{ID: "bank", Name: "Bank", Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "EUR", OpeningBalance: money.New(200_000, "EUR")}) // more than what stays at all times
	before := toSpend()
	kerneltest.Seed(t, f, kernel.Accounts, domain.Account{ID: "fund", Name: "Fund", Class: domain.ClassAsset, Type: domain.TypeInvestment, Currency: "EUR"})
	kerneltest.Seed(t, f, kernel.Earmarks, domain.Earmark{ID: "later", FromID: "bank", DestinationID: "fund",
		DestinationKind: domain.EarmarkKindAccount, Amount: money.New(700, "EUR"), Currency: "EUR"})
	if left := before - toSpend(); before < 7 || left < 6.99 || left > 7.01 {
		t.Errorf("7.00 is planned, but %v of %v left", left, before)
	}
}

// A goal that pays off a loan shows what was paid off on the loan, and the two count as one place (#734).
func TestFiguresWorkOutDebtGoalFromTheLoan(t *testing.T) {
	f := seeded(t)
	kerneltest.Seed(t, f, kernel.Accounts, domain.Account{
		ID: "car", Name: "Car loan", Class: domain.ClassLiability, Type: domain.TypeLoan,
		Currency: "EUR", LiabilitySign: domain.LiabilityNegativeOwed, OpeningBalance: money.New(-100_000, "EUR"),
		InterestRateAPR: domain.APR(6), BalanceAsOf: day(1),
	})
	kerneltest.Seed(t, f, kernel.Transactions, domain.Transaction{
		ID: "pay-car", AccountID: "car", Date: day(10), Amount: money.New(25_000, "EUR"),
	})
	kerneltest.Seed(t, f, kernel.Goals, domain.Goal{
		ID: "payoff", Name: "Pay off car", AccountID: "car",
		TargetAmount: money.New(100_000, "EUR"), CurrentAmount: money.New(1_000, "EUR"),
		CreatedAt: day(1),
	})
	h := read(t, f, func(r kernel.Reader) (*figures.Household, error) {
		return kernelread.Figures(r, figures.MonthOf(kerneltest.Now), "")
	})
	if saved, err := h.Value("goal_pay_off_car_saved"); err != nil || saved.String() != "250" {
		t.Errorf("goal_pay_off_car_saved = %v, %v; want 250", saved, err)
	}
	if rem, err := h.Value("goal_pay_off_car_remaining"); err != nil || rem.String() != "750" {
		t.Errorf("goal_pay_off_car_remaining = %v, %v; want 750", rem, err)
	}
	// seeded(t) has 2 asset accounts (euro, dollar) + 1 loan with its payoff goal = 3 destinations (not 4).
	if count, err := h.Value("alloc_destination_count"); err != nil || count.String() != "3" {
		t.Errorf("alloc_destination_count = %v, %v; want 3", count, err)
	}
}
