// SPDX-License-Identifier: MIT

package datasetmerge

import (
	"os"
	"regexp"
	"slices"
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/prefs"
	"github.com/monstercameron/CashFlux/internal/roundups"
	"github.com/monstercameron/CashFlux/internal/store"
)

func leftHouse(preferences string, values map[string]string) store.Dataset {
	return store.Dataset{
		Accounts: []domain.Account{{ID: "chk", Name: "Checking", Currency: "USD", Type: domain.TypeChecking},
			{ID: "sav", Name: "Savings", Currency: "USD", Type: domain.TypeSavings}},
		Goals:      []domain.Goal{{ID: "trip", Name: "Trip", AccountID: "sav"}},
		Budgets:    []domain.Budget{{ID: "food", Name: "Food"}},
		KV:         values,
		SettingsKV: map[string]string{prefs.StorageKey: preferences},
	}
}

func TestTheReportNamesWhatStops(t *testing.T) {
	const (
		roundUp  = `{"roundUpEnabled":true,"roundUpFromAccountId":"chk","roundUpToAccountId":"sav"}`
		spare    = `{"sweepEnabled":true,"sweepFromAccountId":"chk","sweepToAccountId":"sav","sweepBufferMinor":50000}`
		goalRule = `{"enabled":true,"targetGoalId":"trip","accountIds":["chk"]}`
		leftover = `{"enabled":true,"targetGoalId":"trip","budgetIds":["food"]}`
	)
	goals := map[string]string{roundups.RuleKey: goalRule}
	for name, c := range map[string]struct {
		target, source store.Dataset
		want           []Setting
	}{
		"nothing is on":           {leftHouse(``, nil), leftHouse(``, nil), nil},
		"round-up":                {leftHouse(``, nil), leftHouse(roundUp, nil), []Setting{MonthlyRoundUp}},
		"round-up in both":        {leftHouse(roundUp, nil), leftHouse(roundUp, nil), nil},
		"round-up only in target": {leftHouse(roundUp, nil), leftHouse(``, nil), nil},
		"round-up that is off": {leftHouse(``, nil),
			leftHouse(`{"roundUpEnabled":false,"roundUpFromAccountId":"chk","roundUpToAccountId":"sav"}`, nil), nil},
		"round-up from an account that is gone": {leftHouse(``, nil),
			leftHouse(`{"roundUpEnabled":true,"roundUpFromAccountId":"old","roundUpToAccountId":"sav"}`, nil), nil},
		"round-up that rests for a goal": {leftHouse(``, nil), leftHouse(roundUp, goals), []Setting{GoalRoundUps}},
		"spare money":                    {leftHouse(``, nil), leftHouse(spare, nil), []Setting{MonthlySpare}},
		"spare money with another rest": {leftHouse(`{"sweepEnabled":true,"sweepFromAccountId":"chk","sweepToAccountId":"sav","sweepBufferMinor":100}`, nil),
			leftHouse(spare, nil), []Setting{MonthlySpare}},
		"goal":          {leftHouse(``, nil), leftHouse(``, goals), []Setting{GoalRoundUps}},
		"goal in both":  {leftHouse(``, goals), leftHouse(``, goals), nil},
		"left in month": {leftHouse(``, nil), leftHouse(``, map[string]string{leftoverRule: leftover}), []Setting{BudgetLeftovers}},
		"week, payday and dates": {leftHouse(``, nil), leftHouse(`{"weekStart":"monday","payCycleAnchor":"2026-03-13","dateStyle":"iso"}`, nil),
			[]Setting{WeekStart, Payday, DateStyle}},
		"what the app starts with": {leftHouse(``, nil), leftHouse(`{"weekStart":"sunday","dateStyle":"long"}`, nil), nil},
		"reminders": {leftHouse(``, nil), leftHouse(``, map[string]string{"cashflux:tx-filter": `{"a":1}`, "cashflux:nav-menu:m": `{"a":1}`}),
			[]Setting{Look}},
	} {
		if _, report := merged(t, written(t, c.target), written(t, c.source)); !slices.Equal(report.NotTaken, c.want) {
			t.Errorf("%s: %v is named, want %v", name, report.NotTaken, c.want)
		}
	}
}

// The account of the source gets another id, so the round-up of the target is about another account.
func TestARoundUpOfAnotherAccountIsNamed(t *testing.T) {
	const on = `{"roundUpEnabled":true,"roundUpFromAccountId":"chk","roundUpToAccountId":"sav"}`
	target, source := leftHouse(on, nil), leftHouse(on, nil)
	source.Accounts[0].Name = "Their checking"
	if _, report := merged(t, written(t, target), written(t, source)); !slices.Equal(report.NotTaken, []Setting{MonthlyRoundUp}) {
		t.Errorf("%v is named, want the round-up", report.NotTaken)
	}
}

// Everything the kernel records of the choices of a household comes along or is named.
func TestEveryStoredChoiceComesAlongOrIsNamed(t *testing.T) {
	raw, err := os.ReadFile("../kernel/recorded.go")
	if err != nil {
		t.Fatal(err)
	}
	elsewhere := map[string]string{
		"cashflux:goals:roundupconfig": "rulesLeft",
		"cashflux:budgets:":            "rulesLeft, and which months were dealt with",
		"cashflux:sampleActive":        "that this is the example",
		"recurring-occurrence:":        "comes along, see bills.BookedPrefix",
	}
	names := regexp.MustCompile(`(?m)^\t"([^"]+)":\s+allKept`).FindAllStringSubmatch(string(raw), -1)
	if len(names) < 40 {
		t.Fatalf("only %d names found", len(names))
	}
	state := &join{carries: carriedValues()}
	for _, m := range names {
		_, comes := state.carriedAs(m[1])
		if _, named := settingOf(m[1]); !comes && !named && elsewhere[m[1]] == "" {
			t.Errorf("%s neither comes along nor is named", m[1])
		}
	}
}
