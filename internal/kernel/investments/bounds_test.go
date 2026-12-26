// SPDX-License-Identifier: MIT

package investments_test

import (
	"errors"
	"math"
	"testing"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/investments"
	"github.com/monstercameron/CashFlux/internal/money"
)

func TestInvestmentsRefuseAmountsAboveMax(t *testing.T) {
	_, api := traded(t)
	over := money.MaxMinor + 1
	quad := int64(5_000_000_000_000_000_000)

	wantRange := func(t *testing.T, label string, err error, field string) {
		t.Helper()
		var invalid *kernel.InvalidError
		if !errors.As(err, &invalid) || len(invalid.Problems) == 0 ||
			invalid.Problems[0].Code != investments.ProblemRange || invalid.Problems[0].Field != field {
			t.Errorf("%s: got %v, want %s=%s", label, err, field, investments.ProblemRange)
		}
	}

	// 1. Add refuses Paid exceeding MaxMinor.
	_, err := api.Add(t.Context(), investments.Draft{
		ID: "h-over", AccountID: "broker", Shares: one, Paid: ref(usd(over)),
		Details: investments.Details{Name: "Huge"},
	})
	wantRange(t, "Add paid over max", err, "paid")

	// Add refuses Shares * Price value exceeding MaxMinor ($10 trillion = 10^15 cents).
	_, err = api.Add(t.Context(), investments.Draft{
		ID: "h-val-over", AccountID: "broker", Shares: 1_000_000_000 * one, Price: price(10_000*one, "USD"),
		Details: investments.Details{Name: "Huge Value"},
	})
	wantRange(t, "Add value over max", err, "shares")

	// Seed a normal holding for Buy, Edit, Sell, RecordIncome.
	works(t)(api.Add(t.Context(), investments.Draft{
		ID: "ok", AccountID: "broker", Shares: 10 * one, Paid: ref(usd(1000_00)), Bought: on(2025, 1, 1),
		Details: investments.Details{Name: "Normal"},
	}))
	h := open(t, api, "ok")

	// 2. Edit refuses Paid exceeding MaxMinor.
	_, err = api.Edit(t.Context(), investments.Edit{
		HoldingID: "ok", AccountID: "broker", Stamp: h.Stamp, Shares: 10 * one, Paid: ref(usd(quad)),
		Details: h.Details,
	})
	wantRange(t, "Edit paid quadrillion", err, "paid")

	// 3. Buy refuses Paid exceeding MaxMinor.
	_, err = api.Buy(t.Context(), investments.Purchase{
		ID: "buy-over", HoldingID: "ok", Day: today, Shares: one, Paid: usd(over),
	})
	wantRange(t, "Buy paid over max", err, "paid")

	// 4. Sell refuses Received exceeding MaxMinor.
	_, err = api.Sell(t.Context(), investments.Order{
		ID: "sell-over", HoldingID: "ok", Day: today, Shares: one, Received: usd(math.MaxInt64), Stamp: h.Stamp,
	})
	wantRange(t, "Sell received MaxInt64", err, "received")

	// 5. RecordIncome (dividend) refuses Amount exceeding MaxMinor.
	_, err = api.RecordIncome(t.Context(), investments.Income{
		ID: "div-over", HoldingID: "ok", Day: today, Amount: usd(over), CategoryID: "div",
	})
	wantRange(t, "RecordIncome over max", err, "amount")
}
