// SPDX-License-Identifier: MIT

package syncengine

import (
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/auditlog"
	"github.com/monstercameron/CashFlux/internal/store"
)

func TestClearedByAgeMatchesTrimHistoryBoundary(t *testing.T) {
	now := time.Date(2026, 12, 27, 12, 0, 0, 0, time.UTC)
	entry := func(id, recID string, at time.Time) auditlog.Entry {
		return auditlog.Entry{
			ID:      id,
			At:      at,
			Command: "transactions.edit",
			Action:  "updated",
			Changes: auditlog.Changes{{Table: "transactions", ID: recID, Before: "a", After: "b"}},
		}
	}

	serverRecent := []auditlog.Entry{entry("srv-recent", "x1", now.AddDate(0, 0, -20))}

	// Just past 12 calendar months before now, even though newest entry is 20 days before now:
	// TrimHistory running at now deletes this entry, so it must be recognized as cleared by age.
	justTrimmed := entry("old-12m1d", "x-old", now.AddDate(0, -12, -1))
	if !ClearedByAge(justTrimmed, serverRecent, now) {
		t.Fatalf("entry 12m+1d before refTime was not recognized as cleared by age")
	}

	// Within 1-day clock skew of 12 months before now (e.g. another timezone trimmed it today).
	clockSkew := entry("old-skew", "x-skew", now.AddDate(0, -12, 0).Add(6*time.Hour))
	if !ClearedByAge(clockSkew, serverRecent, now) {
		t.Fatalf("entry within 1-day clock skew of 12-month boundary was not recognized as cleared by age")
	}

	// 11 months old: too recent for TrimHistory, must count as genuinely dropped.
	recentDrop := entry("recent-11m", "x2", now.AddDate(0, -11, 0))
	if ClearedByAge(recentDrop, serverRecent, now) {
		t.Fatalf("11-month-old entry wrongly marked as cleared by age")
	}

	// Zero timestamp: TrimHistory explicitly skips zero-time entries, so never cleared by age.
	zeroTime := entry("zero", "x-zero", time.Time{})
	if ClearedByAge(zeroTime, serverRecent, now) {
		t.Fatalf("zero-timestamp entry wrongly marked as cleared by age")
	}

	// Older entry still present on server: proves server did not run TrimHistory past e.At.
	serverWithOlder := []auditlog.Entry{
		entry("srv-ancient", "x-anc", now.AddDate(0, -14, 0)),
		entry("srv-recent", "x1", now),
	}
	olderDropped := entry("dropped-13m", "x-13m", now.AddDate(0, -13, 0))
	if ClearedByAge(olderDropped, serverWithOlder, now) {
		t.Fatalf("entry newer than oldest server entry wrongly marked as cleared by age")
	}

	// Identical command on server (different entry ID, same changes) must also be excluded.
	identicalOnServer := entry("local-same-as-srv", "x1", now.AddDate(0, 0, -20))

	// droppedElsewhere must exclude the 12m+1d trimmed entry and identical command, keeping only recentDrop.
	localAll := []auditlog.Entry{justTrimmed, recentDrop, identicalOnServer, serverRecent[0]}
	stale := droppedElsewhere(localAll, nil, serverRecent, true, store.Dataset{}, store.Dataset{}, now)
	if len(stale) != 1 || stale[0].ID != recentDrop.ID {
		t.Fatalf("droppedElsewhere = %+v, want only [%s]", stale, recentDrop.ID)
	}
}
