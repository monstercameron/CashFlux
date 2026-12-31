// SPDX-License-Identifier: MIT

package syncengine_test

import (
	"encoding/json"
	"slices"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/store"
	"github.com/monstercameron/CashFlux/internal/syncengine"
)

func TestOverflowPoolTwoDeviceConcurrentDrawConflict(t *testing.T) {
	key := "cashflux:budgets:overflow-pool:USD"
	rawA, err := json.Marshal(domain.OverflowPoolLedger{
		Currency: "USD",
		Draws: []domain.OverflowDraw{{
			ID: "d-a", BudgetID: "dining", PeriodStart: "2026-03-01",
			At: time.Date(2026, time.March, 10, 0, 0, 0, 0, time.UTC), AmountMinor: 3000,
		}},
	})
	if err != nil {
		t.Fatal(err)
	}
	rawB, err := json.Marshal(domain.OverflowPoolLedger{
		Currency: "USD",
		Draws: []domain.OverflowDraw{{
			ID: "d-b", BudgetID: "travel", PeriodStart: "2026-03-01",
			At: time.Date(2026, time.March, 11, 0, 0, 0, 0, time.UTC), AmountMinor: 3000,
		}},
	})
	if err != nil {
		t.Fatal(err)
	}
	local := []store.RecordChange{{Table: "app_kv", ID: key, After: rawA}}
	remote := []syncengine.ChangeBatch{{
		Version:  syncengine.BatchFormatVersion,
		ChangeID: "c-remote",
		DeviceID: "dev-2",
		Kind:     syncengine.BatchKindRecords,
		Changes:  []store.RecordChange{{Table: "app_kv", ID: key, After: rawB}},
	}}
	res := syncengine.ReconcileBatches(local, false, remote)
	wantKey := syncengine.RecordKey{Table: "app_kv", ID: key}
	if !slices.Contains(res.CollidingKeys, wantKey) {
		t.Fatalf("expected collision on %s, got %+v", wantKey, res)
	}
}
