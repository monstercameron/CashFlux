// SPDX-License-Identifier: MIT

package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/auditlog"
)

func TestAuditIndexFractionsAndTimezonesOrderCorrectly(t *testing.T) {
	ctx := context.Background()
	s, err := NewMemory()
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()

	base := time.Date(2026, 6, 15, 12, 0, 0, 0, time.UTC)
	plus530 := time.FixedZone("IST", 5*3600+1800)
	minus08 := time.FixedZone("PST", -8*3600)

	entries := []auditlog.Entry{
		{ID: "e-z", At: base, Command: "c", Action: "added"},
		{ID: "e-ns1", At: base.Add(1 * time.Nanosecond), Command: "c", Action: "added"},
		{ID: "e-ms5", At: base.Add(500 * time.Millisecond), Command: "c", Action: "added"},
		// Same instant as base + 2s, written in +05:30.
		{ID: "e-tz-plus", At: base.Add(2 * time.Second).In(plus530), Command: "c", Action: "added"},
		// Earlier than base (base - 100ms), written in -08:00.
		{ID: "e-tz-minus", At: base.Add(-100 * time.Millisecond).In(minus08), Command: "c", Action: "added"},
		// Tie on exact instant with different IDs: ordered by id ASC.
		{ID: "e-tie-b", At: base.Add(5 * time.Second), Command: "c", Action: "added"},
		{ID: "e-tie-a", At: base.Add(5 * time.Second), Command: "c", Action: "added"},
	}
	for _, e := range entries {
		if err := s.PutAuditEntry(e); err != nil {
			t.Fatal(err)
		}
	}
	got, _, hasMore, err := s.AuditIndexPage(ctx, nil, 10)
	if err != nil {
		t.Fatal(err)
	}
	if hasMore {
		t.Fatalf("expected hasMore=false")
	}
	var ids []string
	for _, e := range got {
		ids = append(ids, e.ID)
	}
	want := []string{"e-tie-a", "e-tie-b", "e-tz-plus", "e-ms5", "e-ns1", "e-z", "e-tz-minus"}
	if !slices.Equal(ids, want) {
		t.Fatalf("got order %v, want %v", ids, want)
	}
}

func TestAuditIndexExcludedFromBackupAndSyncCapture(t *testing.T) {
	ctx := context.Background()
	s, err := NewMemory()
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()

	for _, tbl := range allRecordTables() {
		if tbl.name == auditIndexTable || tbl.name == auditIndexMetaTable {
			t.Fatalf("derived table %s must not be in allRecordTables()", tbl.name)
		}
	}
	base := time.Date(2026, 6, 15, 12, 0, 0, 0, time.UTC)
	raw, _ := json.Marshal(auditlog.Entry{ID: "h1", At: base, Command: "transactions.add", Action: "added"})
	cur, err := s.ChangeCursor()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.CommitAt(ctx, cur, []RecordChange{{Table: "audit_log", ID: "h1", After: raw}}); err != nil {
		t.Fatal(err)
	}
	// Verify change journal recorded audit_log only, never audit_log_index.
	_, changes, err := s.ChangesSince(cur)
	if err != nil {
		t.Fatal(err)
	}
	for _, ch := range changes {
		if ch.Table == auditIndexTable || ch.Table == auditIndexMetaTable {
			t.Fatalf("sync change capture leaked derived table %s", ch.Table)
		}
	}
	// Verify backup Snapshot round-trip keeps audit_log and rebuilds index cleanly.
	ds, err := s.Snapshot()
	if err != nil {
		t.Fatal(err)
	}
	if len(ds.AuditEntries) != 1 || ds.AuditEntries[0].ID != "h1" {
		t.Fatalf("unexpected snapshot audit entries: %+v", ds.AuditEntries)
	}
	s2, err := NewMemory()
	if err != nil {
		t.Fatal(err)
	}
	defer s2.Close()
	if err := s2.Load(ds); err != nil {
		t.Fatal(err)
	}
	st, err := s2.AuditIndexStatus(ctx)
	if err != nil || !st.Ready || st.Total != 1 || st.Indexed != 1 {
		t.Fatalf("after restore: st=%+v err=%v", st, err)
	}
}

func TestAuditIndexSyncUndoRedoAndOlderVersionGap(t *testing.T) {
	ctx := context.Background()
	s, err := NewMemory()
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()

	base := time.Date(2026, 6, 15, 12, 0, 0, 0, time.UTC)
	mk := func(id string, offsetSec int, cmd, action string) RecordChange {
		raw, _ := json.Marshal(auditlog.Entry{ID: id, At: base.Add(time.Duration(offsetSec) * time.Second), Command: cmd, Action: action})
		return RecordChange{Table: "audit_log", ID: id, After: raw}
	}
	// Normal command via CommitAt + undo/redo via CommitAt + sync via TurnAt.
	cur, _ := s.ChangeCursor()
	cur, err = s.CommitAt(ctx, cur, []RecordChange{mk("c1", 1, "transactions.add", "added")})
	if err != nil {
		t.Fatal(err)
	}
	cur, err = s.CommitAt(ctx, cur, []RecordChange{mk("u1", 2, "undo", auditlog.ActionUndone)})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.TurnAt(ctx, cur, []RecordChange{mk("s1", 3, "transactions.edit", "updated")}); err != nil {
		t.Fatal(err)
	}
	st, err := s.AuditIndexStatus(ctx)
	if err != nil || !st.Ready || st.Total != 3 || st.Indexed != 3 {
		t.Fatalf("after commit+undo+sync: st=%+v err=%v", st, err)
	}

	// Simulate an older app version writing directly to audit_log and deleting c1.
	oldRaw, _ := json.Marshal(auditlog.Entry{ID: "zzz-old", At: base.Add(4 * time.Second), Command: "legacy", Action: "added"})
	if _, err := s.db.ExecContext(ctx, "INSERT INTO audit_log(id, data) VALUES(?, ?)", "zzz-old", string(oldRaw)); err != nil {
		t.Fatal(err)
	}
	if _, err := s.db.ExecContext(ctx, "DELETE FROM audit_log WHERE id = ?", "c1"); err != nil {
		t.Fatal(err)
	}
	st, err = s.AuditIndexStatus(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if st.Ready {
		t.Fatal("expected index to detect older-version gap (Ready=false)")
	}
	for !st.Ready {
		st, err = s.StepAuditIndex(ctx, 25*time.Millisecond)
		if err != nil {
			t.Fatal(err)
		}
	}
	if st.Total != 3 || st.Indexed != 3 {
		t.Fatalf("after gap fill: st=%+v, want 3/3", st)
	}
	page, _, _, err := s.AuditIndexPage(ctx, nil, 10)
	if err != nil {
		t.Fatal(err)
	}
	var ids []string
	for _, e := range page {
		ids = append(ids, e.ID)
	}
	if !slices.Equal(ids, []string{"zzz-old", "s1", "u1"}) {
		t.Fatalf("after gap fill page=%v, want [zzz-old s1 u1]", ids)
	}
}

func TestAuditIndexMissingOrDamagedRebuildsWithoutTouchingHistory(t *testing.T) {
	ctx := context.Background()
	s, err := NewMemory()
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()

	base := time.Date(2026, 6, 15, 12, 0, 0, 0, time.UTC)
	for i := range 5 {
		if err := s.PutAuditEntry(auditlog.Entry{ID: fmt.Sprintf("e-%d", i), At: base.Add(time.Duration(i) * time.Second), Command: "c", Action: "added"}); err != nil {
			t.Fatal(err)
		}
	}
	// Missing table.
	if err := s.DropAuditIndex(ctx); err != nil {
		t.Fatal(err)
	}
	st, err := s.AuditIndexStatus(ctx)
	if err != nil || st.Ready || st.Total != 5 {
		t.Fatalf("after drop: st=%+v err=%v", st, err)
	}
	for !st.Ready {
		st, err = s.StepAuditIndex(ctx, 25*time.Millisecond)
		if err != nil {
			t.Fatal(err)
		}
	}
	// Damaged meta version.
	if _, err := s.db.ExecContext(ctx, "UPDATE "+auditIndexMetaTable+" SET v = '999' WHERE k = 'version'"); err != nil {
		t.Fatal(err)
	}
	st, err = s.AuditIndexStatus(ctx)
	if err != nil || st.Ready || st.Total != 5 {
		t.Fatalf("after corrupt version: st=%+v err=%v", st, err)
	}
	for !st.Ready {
		st, err = s.StepAuditIndex(ctx, 25*time.Millisecond)
		if err != nil {
			t.Fatal(err)
		}
	}
	var historyCount int
	if err := s.db.QueryRowContext(ctx, "SELECT COUNT(*) FROM audit_log").Scan(&historyCount); err != nil || historyCount != 5 {
		t.Fatalf("history tampered: count=%d err=%v", historyCount, err)
	}
}

func TestAuditIndexPagingWithNewEntriesNeitherRepeatsNorSkips(t *testing.T) {
	ctx := context.Background()
	s, err := NewMemory()
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()

	base := time.Date(2026, 6, 15, 12, 0, 0, 0, time.UTC)
	for i := range 12 {
		if err := s.PutAuditEntry(auditlog.Entry{
			ID: fmt.Sprintf("orig-%02d", i), At: base.Add(time.Duration(i) * time.Minute),
			Command: "transactions.add", Action: "added",
		}); err != nil {
			t.Fatal(err)
		}
	}

	p1, cur, hasMore, err := s.AuditIndexPage(ctx, nil, 5)
	if err != nil || !hasMore || len(p1) != 5 {
		t.Fatalf("page 1: len=%d hasMore=%v err=%v", len(p1), hasMore, err)
	}
	// Insert newer entries between page 1 and page 2.
	for i := range 3 {
		if err := s.PutAuditEntry(auditlog.Entry{
			ID: fmt.Sprintf("new-%02d", i), At: base.Add(time.Duration(20+i) * time.Minute),
			Command: "transactions.add", Action: "added",
		}); err != nil {
			t.Fatal(err)
		}
	}
	var seen []string
	for _, e := range p1 {
		seen = append(seen, e.ID)
	}
	for hasMore {
		var p []auditlog.Entry
		p, cur, hasMore, err = s.AuditIndexPage(ctx, cur, 5)
		if err != nil {
			t.Fatal(err)
		}
		for _, e := range p {
			seen = append(seen, e.ID)
		}
	}
	if len(seen) != 12 {
		t.Fatalf("got %d entries while paging across new writes, want 12: %v", len(seen), seen)
	}
	for i := range 12 {
		want := fmt.Sprintf("orig-%02d", 11-i)
		if seen[i] != want {
			t.Fatalf("pos %d: got %s, want %s", i, seen[i], want)
		}
	}
}

func TestAuditIndexResumeAndChunkBudget100k(t *testing.T) {
	ctx := context.Background()
	s, err := NewMemory()
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()

	const n = 100_000
	entries := make([]auditlog.Entry, n)
	base := time.Date(2026, 12, 24, 12, 0, 0, 0, time.UTC)
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	stmt, err := tx.PrepareContext(ctx, "INSERT INTO audit_log(id, data) VALUES(?, ?)")
	if err != nil {
		t.Fatal(err)
	}
	for i := range entries {
		e := auditlog.Entry{
			ID:      fmt.Sprintf("k-%06d", i),
			At:      base.Add(-time.Duration(i*60) * time.Second),
			Command: "transactions.edit",
			Action:  "updated",
			Actor:   "user",
		}
		raw, _ := json.Marshal(e)
		if _, err := stmt.ExecContext(ctx, e.ID, string(raw)); err != nil {
			t.Fatal(err)
		}
	}
	_ = stmt.Close()
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}

	// Simulate partial backfill interrupted mid-way, then resumed from persisted meta cursor.
	st, err := s.StepAuditIndex(ctx, 15*time.Millisecond)
	if err != nil {
		t.Fatal(err)
	}
	if st.Ready || st.Cursor == "" {
		t.Fatalf("expected partial backfill progress with saved cursor, got %+v", st)
	}
	var maxStep time.Duration
	steps := 1
	for !st.Ready {
		t0 := time.Now()
		st, err = s.StepAuditIndex(ctx, 15*time.Millisecond)
		d := time.Since(t0)
		if d > maxStep {
			maxStep = d
		}
		steps++
		if err != nil {
			t.Fatal(err)
		}
	}
	t.Logf("100k backfill completed in %d steps, maxStep=%v", steps, maxStep)
	if steps < 2 {
		t.Errorf("backfill completed in %d step(s), expected incremental chunking", steps)
	}
	if maxStep > 5*time.Second {
		t.Errorf("backfill step took %v, expected bounded chunking", maxStep)
	}
	tOpen := time.Now()
	page, _, hasMore, err := s.AuditIndexPage(ctx, nil, 50)
	if err != nil || !hasMore || len(page) != 50 || page[0].ID != "k-000000" {
		t.Fatalf("page: len=%d first=%v hasMore=%v err=%v", len(page), page[0].ID, hasMore, err)
	}
	counts, err := s.AuditIndexCounts(ctx, []AuditDayRange{{StartSec: base.AddDate(0, 0, -1).Unix(), EndSec: base.AddDate(0, 0, 1).Unix()}})
	if err != nil || counts.Total != n {
		t.Fatalf("counts: total=%d err=%v", counts.Total, err)
	}
	openDur := time.Since(tOpen)
	t.Logf("100k indexed page + count: %v (total=%d)", openDur, counts.Total)
	if openDur > time.Second {
		t.Errorf("indexed open took %v, want < 1s", openDur)
	}
}

func TestAuditIndexVacuumMidBackfillAndRollback(t *testing.T) {
	ctx := context.Background()
	s, err := NewMemory()
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()

	base := time.Date(2026, 6, 15, 12, 0, 0, 0, time.UTC)
	const n = 200
	for i := range n {
		if err := s.PutAuditEntry(auditlog.Entry{
			ID:      fmt.Sprintf("v-%04d", i),
			At:      base.Add(time.Duration(i) * time.Minute),
			Command: "transactions.add",
			Action:  "added",
		}); err != nil {
			t.Fatal(err)
		}
	}

	// Verify rolled-back transaction keeps audit_log and audit_log_index in agreement.
	cur, err := s.ChangeCursor()
	if err != nil {
		t.Fatal(err)
	}
	badRaw, _ := json.Marshal(auditlog.Entry{ID: "rb-1", At: base.Add(999 * time.Minute), Command: "transactions.add", Action: "added"})
	// Trigger a rollback using an invalid JSON record in the same CommitAt batch.
	if _, err := s.CommitAt(ctx, cur, []RecordChange{
		{Table: "audit_log", ID: "rb-1", After: badRaw},
		{Table: "audit_log", ID: "rb-bad", After: json.RawMessage(`{not-json`)},
	}); err == nil {
		t.Fatal("expected CommitAt with invalid JSON to fail and roll back")
	}
	var logCount, idxCount int
	if err := s.db.QueryRowContext(ctx, "SELECT COUNT(*) FROM audit_log WHERE id = 'rb-1'").Scan(&logCount); err != nil {
		t.Fatal(err)
	}
	if err := s.db.QueryRowContext(ctx, "SELECT COUNT(*) FROM "+auditIndexTable+" WHERE id = 'rb-1'").Scan(&idxCount); err != nil {
		t.Fatal(err)
	}
	if logCount != 0 || idxCount != 0 {
		t.Fatalf("rollback leaked row: log=%d idx=%d", logCount, idxCount)
	}

	// Backfill halfway after dropping the index, delete early rows, VACUUM + SerializeSQLite, reopen, finish.
	if err := s.DropAuditIndex(ctx); err != nil {
		t.Fatal(err)
	}
	st, err := s.AuditIndexStatus(ctx)
	if err != nil || st.Ready {
		t.Fatalf("after drop: st=%+v err=%v", st, err)
	}
	// Run exactly 3 sub-batches (75 rows from the high-rowid end).
	for range 3 {
		if _, err := s.stepAuditIndexOnce(ctx); err != nil {
			t.Fatal(err)
		}
	}
	// Record cursor and verify rows deleted below the cursor shift rowids on VACUUM.
	var beforeRowID int64
	if err := s.db.QueryRowContext(ctx, "SELECT rowid FROM audit_log WHERE id = 'v-0100'").Scan(&beforeRowID); err != nil {
		t.Fatal(err)
	}
	for i := range 20 {
		if _, err := s.db.ExecContext(ctx, "DELETE FROM audit_log WHERE id = ?", fmt.Sprintf("v-%04d", i)); err != nil {
			t.Fatal(err)
		}
	}
	raw, err := s.SerializeSQLite()
	if err != nil {
		t.Fatal(err)
	}
	db2, err := sql.Open("sqlite3", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	db2.SetMaxOpenConns(1)
	defer func() { _ = db2.Close() }()
	if err := deserializeInto(db2, "main", raw); err != nil {
		t.Fatal(err)
	}
	s2 := &SQLiteStore{db: db2}
	var afterRowID int64
	if err := s2.db.QueryRowContext(ctx, "SELECT rowid FROM audit_log WHERE id = 'v-0100'").Scan(&afterRowID); err != nil {
		t.Fatal(err)
	}
	t.Logf("v-0100 rowid before VACUUM=%d, after VACUUM+reopen=%d", beforeRowID, afterRowID)

	// Finish backfill on reopened store and compare exact count & IDs against full audit_log scan.
	st2, err := s2.AuditIndexStatus(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for !st2.Ready {
		st2, err = s2.StepAuditIndex(ctx, 20*time.Millisecond)
		if err != nil {
			t.Fatal(err)
		}
	}
	// Check whether every audit_log row is actually present in audit_log_index.
	var missing int
	if err := s2.db.QueryRowContext(ctx,
		"SELECT COUNT(*) FROM audit_log l LEFT JOIN "+auditIndexTable+" i ON i.id = l.id WHERE i.id IS NULL",
	).Scan(&missing); err != nil {
		t.Fatal(err)
	}
	if missing != 0 {
		t.Fatalf("after VACUUM+reopen+finish, %d audit_log rows are missing from audit_log_index (rowid shifted %d->%d)", missing, beforeRowID, afterRowID)
	}
}
