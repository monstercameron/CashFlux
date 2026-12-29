// SPDX-License-Identifier: MIT

package recurring

import (
	"context"
	"errors"
	"math"
	"reflect"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/money"
)

// A price beyond the largest amount closed every page that adds up what is due. So does an amount to keep.
func TestAnAmountBeyondTheLargestIsRefused(t *testing.T) {
	f, api := setup(t, bill("gym", day(3, 15)))
	before := f.Store.Dump()
	for _, over := range []int64{money.MaxMinor + 1, math.MaxInt64} {
		_, err := api.AcceptPrice(t.Context(), PriceChange{ID: "gym", Price: usd(over)})
		wantCode(t, err, ProblemTooLarge)
		_, err = api.Pay(t.Context(), Payment{ID: "gym", Due: day(3, 15), Amount: usd(over)})
		wantCode(t, err, ProblemTooLarge)
	}
	_, err := api.SetKeep(t.Context(), usd(money.MaxMinor+1))
	wantCode(t, err, ProblemTooLarge)
	if !reflect.DeepEqual(before, f.Store.Dump()) {
		t.Error("a refused amount changed something")
	}
}

// The year of a date is easily mistyped. For the year 9999, Edit looked through a hundred thousand due dates.
func TestAMistypedYearIsRefusedAtOnce(t *testing.T) {
	f, api := setup(t, bill("gym", day(3, 15)))
	before := f.Store.Dump()
	ctx, stop := context.WithTimeout(t.Context(), 10*time.Second)
	defer stop()
	for _, year := range []int{202, 1899, 2201, 9999} {
		far := time.Date(year, time.March, 1, 0, 0, 0, 0, time.UTC)
		form, err := api.Form(ctx, "gym")
		if err != nil {
			t.Fatal(err)
		}
		form.NextDue = far
		_, err = api.Edit(ctx, form)
		wantCode(t, err, kernel.ProblemDay)
		added := draft("ins")
		added.NextDue = far
		_, err = api.Add(ctx, added)
		wantCode(t, err, kernel.ProblemDay)
	}
	if !reflect.DeepEqual(before, f.Store.Dump()) {
		t.Error("a refused date changed something")
	}
}

func wantCode(t *testing.T, err error, code string) {
	t.Helper()
	var invalid *kernel.InvalidError
	if !errors.As(err, &invalid) || invalid.Problems[0].Code != code {
		t.Errorf("got %v, want %s", err, code)
	}
}
