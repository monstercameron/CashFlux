// SPDX-License-Identifier: MIT

package settings_test

import (
	"errors"
	"math"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/settings"
	"github.com/monstercameron/CashFlux/internal/kernelread/aibudget"
	"github.com/monstercameron/CashFlux/internal/money"
)

func TestSettingsRefuseAmountsAboveMax(t *testing.T) {
	_, api, _ := household(t)
	over := money.MaxMinor + 1
	quad := int64(5_000_000_000_000_000_000)

	wantCode := func(t *testing.T, label, code string, err error) {
		t.Helper()
		var invalid *kernel.InvalidError
		if !errors.As(err, &invalid) || len(invalid.Problems) == 0 ||
			invalid.Problems[0].Field != "limit" || invalid.Problems[0].Code != code {
			t.Errorf("%s: got %v, want limit=%s", label, err, code)
		}
	}

	// 1. SetAlert refuses amount threshold > MaxMinor.
	rule := alertOf(t, api, settings.AlertLarge)
	for name, amt := range map[string]int64{
		"over max":    over,
		"quadrillion": quad,
		"MaxInt64":    math.MaxInt64,
	} {
		edit := editOf(rule)
		limit := money.New(amt, "USD")
		edit.Limit = &limit
		_, err := api.SetAlert(t.Context(), edit)
		wantCode(t, "SetAlert "+name, settings.ProblemLimit, err)
	}

	// Boundary: SetAlert at MaxMinor succeeds.
	editOK := editOf(rule)
	atMax := money.New(money.MaxMinor, "USD")
	editOK.Limit = &atMax
	if _, err := api.SetAlert(t.Context(), editOK); err != nil {
		t.Fatalf("SetAlert at MaxMinor: %v", err)
	}

	// 2. SetAILimit refuses what the Assistant cannot count, which is less than MaxMinor.
	for name, amt := range map[string]int64{
		"over the highest": aibudget.MostLimit + 1,
		"at MaxMinor":      money.MaxMinor,
		"MaxInt64":         math.MaxInt64,
	} {
		limit := money.New(amt, "USD")
		_, err := api.SetAILimit(t.Context(), &limit)
		wantCode(t, "SetAILimit "+name, settings.ProblemLimitTooHigh, err)
	}

	// Boundary: the highest limit succeeds.
	highest := money.New(aibudget.MostLimit, "USD")
	if _, err := api.SetAILimit(t.Context(), &highest); err != nil {
		t.Fatalf("SetAILimit at the highest: %v", err)
	}
}

// A payday in the year 12026, which could not be read again, would close every page that counts pay periods.
func TestAPaydayThatCannotBeReadAgainIsRefused(t *testing.T) {
	_, api, _ := household(t)
	_, err := api.SetPayday(t.Context(), time.Date(12026, time.March, 1, 0, 0, 0, 0, time.UTC))
	var invalid *kernel.InvalidError
	if !errors.As(err, &invalid) || invalid.Problems[0].Field != "payday" || invalid.Problems[0].Code != kernel.ProblemDay {
		t.Errorf("got %v, want %s", err, kernel.ProblemDay)
	}
}
