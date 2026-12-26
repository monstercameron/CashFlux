// SPDX-License-Identifier: MIT

package notifications_test

import (
	"testing"

	"github.com/monstercameron/CashFlux/internal/kernel/notifications"
)

func TestHistoryReflectsLiveEscalatedSeverity(t *testing.T) {
	f, n := household(t)
	f.Store.Write(t, "appkv", "cashflux:notify:feed", `[{"id":"bill_due@rec-gym@2026-07-03","title":"Pay Gym membership","at":200,"severity":"critical"}]`)
	f.Store.Write(t, "appkv", "cashflux:notifhistory", `{"items":[{"id":"bill_due@rec-gym@2026-07-03","severity":"warning","message":"Pay Gym membership","at":100}]}`)

	got, err := n.History(t.Context(), notifications.Search{Severity: notifications.Critical})
	if err != nil || len(got.Alerts) != 1 || got.Alerts[0].Severity != notifications.Critical {
		t.Fatalf("history critical filter got %+v, %v", got, err)
	}
	gotWarn, err := n.History(t.Context(), notifications.Search{Severity: notifications.Warning})
	if err != nil || len(gotWarn.Alerts) != 0 {
		t.Fatalf("history warning filter should be empty after live escalation, got %+v, %v", gotWarn, err)
	}
}
