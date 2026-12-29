// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package categories_test

import (
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/categories"
	"github.com/monstercameron/CashFlux/internal/money"
)

// A purchase refunded in full has Active activity and Count 0; the drawer must not say "in 0 transactions".
func TestDrawerZeroCountRefundedInFull(t *testing.T) {
	for _, tc := range []struct {
		name string
		kind categories.Kind
		want string
	}{
		{"spending", categories.Spending, "Everything that went to Gifts in the last 12 months came back."},
		{"income", categories.Income, "Everything that came from Gifts in the last 12 months was given back."},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := examples()
			f.record = func(d *categories.Details) {
				d.Name = "Gifts"
				d.Kind = tc.kind
				d.Activity = categories.Active
				d.Total = kernel.Total{Amount: money.Zero("USD")}
				d.Count = 0
				d.LastUsed = time.Date(2026, 12, 9, 0, 0, 0, 0, time.UTC)
			}
			s := open(t, f, "/categories?open=gifts")
			s.WaitFor(tc.want, has(s, tc.want))
			if strings.Contains(s.Text(), "0 transaction") {
				t.Fatalf("drawer still mentions 0 transactions: %s", s.Text())
			}
		})
	}
}
