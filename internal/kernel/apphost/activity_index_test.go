// SPDX-License-Identifier: MIT

package apphost

import (
	"reflect"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/appstate"
	"github.com/monstercameron/CashFlux/internal/auditlog"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel/activity"
)

// TestActivityIndexedMatchesFullScan verifies that apphost's derived audit_log_index path matches
// activity.New (full scan) exactly for Days, Matching, Opening, and Lately.
func TestActivityIndexedMatchesFullScan(t *testing.T) {
	app, err := appstate.New(nil, false)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = app.Store().Close() }()
	base := app.ClockNow().UTC()
	m1 := domain.Member{ID: "m1", Name: "Alex", Role: domain.RoleOwner, IsDefault: true}
	if err := app.Store().PutMember(m1); err != nil {
		t.Fatal(err)
	}
	entries := []auditlog.Entry{
		{ID: "a1", At: base.Add(-10 * time.Minute), Actor: "user", MemberID: "m1", Action: "added", EntityType: "transaction", EntityID: "tx1", Command: "transactions.add", Summary: "Added"},
		{ID: "a2", At: base.Add(-20 * time.Minute), Actor: "user", MemberID: "m1", Action: "updated", EntityType: "transaction", EntityID: "tx2", Command: "transactions.edit", Summary: "Edited"},
		{ID: "a3", At: base.AddDate(0, 0, -2), Actor: "user", MemberID: "m1", Action: "added", EntityType: "account", EntityID: "ac1", Command: "accounts.add", Summary: "Account"},
		{ID: "a4", At: base.AddDate(0, 0, -10).Add(500 * time.Millisecond), Actor: "user", Action: "added", EntityType: "category", EntityID: "c1", Command: "categories.add", Summary: "Cat"},
	}
	for _, e := range entries {
		if err := app.Store().PutAuditEntry(e); err != nil {
			t.Fatal(err)
		}
	}
	host, err := New(app, Options{})
	if err != nil {
		t.Fatal(err)
	}
	want, err := activity.New(host.Kernel).Page(t.Context(), activity.View{})
	if err != nil {
		t.Fatal(err)
	}
	got, err := host.Activity.Page(t.Context(), activity.View{})
	if err != nil {
		t.Fatal(err)
	}
	if got.Partial {
		t.Fatalf("expected Partial=false when index is ready")
	}
	if got.Matching != want.Matching || got.HasOlder != want.HasOlder {
		t.Fatalf("matching/hasOlder: got (%d,%v), want (%d,%v)", got.Matching, got.HasOlder, want.Matching, want.HasOlder)
	}
	if !reflect.DeepEqual(got.Opening, want.Opening) {
		t.Fatalf("Opening mismatch:\ngot:  %+v\nwant: %+v", got.Opening, want.Opening)
	}
	if !reflect.DeepEqual(got.Lately, want.Lately) {
		t.Fatalf("Lately mismatch:\ngot:  %+v\nwant: %+v", got.Lately, want.Lately)
	}
	if len(got.Days) != len(want.Days) {
		t.Fatalf("Days len: got %d, want %d", len(got.Days), len(want.Days))
	}
	for i := range want.Days {
		if !got.Days[i].Day.Equal(want.Days[i].Day) || len(got.Days[i].Changes) != len(want.Days[i].Changes) {
			t.Fatalf("Day %d mismatch: got %+v want %+v", i, got.Days[i], want.Days[i])
		}
		for j := range want.Days[i].Changes {
			if got.Days[i].Changes[j].ID != want.Days[i].Changes[j].ID {
				t.Fatalf("Day %d change %d id: got %s want %s", i, j, got.Days[i].Changes[j].ID, want.Days[i].Changes[j].ID)
			}
		}
	}
}
