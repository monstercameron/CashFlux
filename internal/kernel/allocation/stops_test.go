// SPDX-License-Identifier: MIT

package allocation_test

import (
	"testing"

	"github.com/monstercameron/CashFlux/internal/kernel/allocation"
	"github.com/monstercameron/CashFlux/internal/money"
)

func TestPlanStops(t *testing.T) {
	usd := func(cents int64) money.Money { return money.New(cents, "USD") }
	amount := usd(10000)
	gets := usd(4000)
	most := usd(8000)
	plan := allocation.Plan{
		Amount: &amount,
		Places: []allocation.Place{{ID: "p1", Gets: &gets, Most: &most}},
	}
	if got, idx := plan.Stops("", nil, 100); got != nil || idx != -1 {
		t.Fatalf("empty placeID: got=%v idx=%d", got, idx)
	}
	if got, idx := plan.Stops("missing", nil, 100); got != nil || idx != -1 {
		t.Fatalf("missing place: got=%v idx=%d", got, idx)
	}
	stops, idx := plan.Stops("p1", map[string]money.Money{"other": usd(3000)}, 100)
	if len(stops) <= 1 || idx < 0 || idx >= len(stops) || stops[idx] != gets {
		t.Fatalf("stops=%v idx=%d, want current gets %v included", stops, idx, gets)
	}
	if stops[len(stops)-1] != usd(7000) {
		t.Fatalf("max stop = %v, want 7000 (10000-3000)", stops[len(stops)-1])
	}
	if got, idx := plan.Stops("p1", map[string]money.Money{"other": usd(10000)}, 100); got != nil || idx != -1 {
		t.Fatalf("no room left: got=%v idx=%d, want nil/-1", got, idx)
	}
}
