// SPDX-License-Identifier: MIT

package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"strconv"
	"time"

	"github.com/monstercameron/CashFlux/internal/auditlog"
	"github.com/monstercameron/CashFlux/internal/dateutil"
)

const (
	auditIndexTable      = "audit_log_index"
	auditIndexMetaTable  = "audit_log_index_meta"
	auditIndexVersion    = "3"
	auditInlineThreshold = 1_000
	auditDefaultBudget   = 15 * time.Millisecond
	auditSubBatchSize    = 10
)

const auditIndexSchemaSQL = `
CREATE TABLE IF NOT EXISTS audit_log_index (
	id          TEXT PRIMARY KEY,
	at_sec      INTEGER NOT NULL,
	at_nsec     INTEGER NOT NULL,
	member_id   TEXT NOT NULL,
	member_name TEXT NOT NULL,
	actor       TEXT NOT NULL,
	command     TEXT NOT NULL,
	action      TEXT NOT NULL,
	cause       TEXT NOT NULL,
	needs       TEXT NOT NULL,
	has_undoes  INTEGER NOT NULL,
	date_only   INTEGER NOT NULL,
	entity_type TEXT NOT NULL,
	entity_id   TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_audit_log_index_order
	ON audit_log_index (at_sec DESC, at_nsec DESC, id ASC);
CREATE INDEX IF NOT EXISTS idx_audit_log_index_time
	ON audit_log_index (at_sec, at_nsec);
CREATE INDEX IF NOT EXISTS idx_audit_log_index_reversals
	ON audit_log_index (id) WHERE has_undoes = 1;
CREATE INDEX IF NOT EXISTS idx_audit_log_index_entity
	ON audit_log_index (entity_id) WHERE entity_id != '';
CREATE INDEX IF NOT EXISTS idx_audit_log_index_date_only
	ON audit_log_index (at_sec DESC, id ASC) WHERE date_only = 1;
CREATE TABLE IF NOT EXISTS audit_log_index_meta (
	k TEXT PRIMARY KEY,
	v TEXT NOT NULL
);
INSERT OR IGNORE INTO audit_log_index_meta(k, v) VALUES
	('version', '3'),
	('done', '1'),
	('phase', 'done'),
	('backfill_id', ''),
	('prune_id', ''),
	('audit_count', '0'),
	('last_id', '');
`

// AuditCursor identifies one position in the derived time-ordered audit_log_index.
// Ordering is strictly (AtSec DESC, AtNsec DESC, ID ASC).
type AuditCursor struct {
	AtSec  int64
	AtNsec int64
	ID     string
}

// AuditIndexStatus reports the completeness of the derived audit_log_index table.
type AuditIndexStatus struct {
	Ready       bool
	Total       int64
	Indexed     int64
	HasDateOnly bool
	Cursor      string
	Phase       string
}

// AuditDayRange is a half-open UTC unix-second interval [StartSec, EndSec) for one local calendar day,
// plus DateSec (midnight UTC of that calendar day) for legacy date-only entries.
type AuditDayRange struct {
	StartSec int64
	EndSec   int64
	DateSec  int64
	HasDate  bool
}

// AuditIndexRow holds the indexed metadata columns needed for Opening and Lately counts without
// decoding full audit_log JSON blobs.
type AuditIndexRow struct {
	ID         string
	AtSec      int64
	AtNsec     int64
	MemberID   string
	MemberName string
	Actor      string
	Command    string
	Action     string
	Cause      string
	Needs      string
	HasUndoes  bool
	DateOnly   bool
	EntityType string
	EntityID   string
	Count      int
}

// AuditDayCount summarizes one day's count rows returned by AuditIndexCounts.
type AuditDayCount struct {
	Count    int
	Unsigned int
	Rows     []AuditIndexRow
}

// AuditIndexCounts holds exact counts computed directly from audit_log_index.
type AuditIndexCounts struct {
	Total int
	Days  []AuditDayCount
}

type auditExecer interface {
	Exec(query string, args ...any) (sql.Result, error)
	QueryRow(query string, args ...any) *sql.Row
}

// ensureAuditIndex verifies the derived table exists and passes a structural integrity check
// once per store handle (and cheap version check on subsequent calls). If missing or damaged, it is
// dropped and recreated without touching audit_log.
func (s *SQLiteStore) ensureAuditIndex(ctx context.Context) error {
	s.setupMu.Lock()
	defer s.setupMu.Unlock()
	if s.auditIndexChecked {
		var ver string
		if err := s.db.QueryRowContext(ctx, "SELECT v FROM "+auditIndexMetaTable+" WHERE k = 'version'").Scan(&ver); err == nil && ver == auditIndexVersion {
			return nil
		}
		s.auditIndexChecked = false
	}
	if s.auditIndexHealthy(ctx) {
		s.auditIndexChecked = true
		return nil
	}
	if err := s.resetAuditIndexLocked(ctx); err != nil {
		return err
	}
	s.auditIndexChecked = true
	return nil
}

func (s *SQLiteStore) auditIndexHealthy(ctx context.Context) bool {
	var ver string
	err := s.db.QueryRowContext(ctx, "SELECT v FROM "+auditIndexMetaTable+" WHERE k = 'version'").Scan(&ver)
	if err != nil || ver != auditIndexVersion {
		return false
	}
	// Verify required columns, the time-order index, and the table count cheaply without running
	// PRAGMA integrity_check (which takes ~950 ms on 100k entries in js/wasm).
	rows, err := s.db.QueryContext(ctx, "SELECT id, at_sec, at_nsec, member_id, member_name, actor, command, action, cause, needs, has_undoes, date_only, entity_type, entity_id FROM "+auditIndexTable+" ORDER BY at_sec DESC, at_nsec DESC, id ASC LIMIT 1")
	if err != nil {
		return false
	}
	_ = rows.Close()
	if err := rows.Err(); err != nil {
		return false
	}
	var cnt int64
	if err := s.db.QueryRowContext(ctx, "SELECT COUNT(*) FROM "+auditIndexTable).Scan(&cnt); err != nil {
		return false
	}
	return cnt >= 0
}

func (s *SQLiteStore) resetAuditIndexLocked(ctx context.Context) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("store: begin reset audit index: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	if err := recreateAuditIndexTx(tx); err != nil {
		return err
	}
	return tx.Commit()
}

func recreateAuditIndexTx(tx *sql.Tx) error {
	if _, err := tx.Exec("DROP TABLE IF EXISTS " + auditIndexTable); err != nil {
		return fmt.Errorf("store: drop audit index: %w", err)
	}
	if _, err := tx.Exec("DROP TABLE IF EXISTS " + auditIndexMetaTable); err != nil {
		return fmt.Errorf("store: drop audit index meta: %w", err)
	}
	if _, err := tx.Exec(auditIndexSchemaSQL); err != nil {
		return fmt.Errorf("store: create audit index: %w", err)
	}
	return setAuditMeta(tx, map[string]string{
		"version":     auditIndexVersion,
		"done":        "0",
		"phase":       "scan",
		"backfill_id": "",
		"prune_id":    "",
		"audit_count": "-1",
		"last_id":     "",
	})
}

func setAuditMeta(q auditExecer, kv map[string]string) error {
	for k, v := range kv {
		if _, err := q.Exec(
			"INSERT INTO "+auditIndexMetaTable+"(k, v) VALUES(?, ?) ON CONFLICT(k) DO UPDATE SET v = excluded.v",
			k, v,
		); err != nil {
			return fmt.Errorf("store: write audit index meta %s: %w", k, err)
		}
	}
	return nil
}

func getAuditMeta(q rowQuerier, key string) (string, bool) {
	var v string
	if err := q.QueryRow("SELECT v FROM "+auditIndexMetaTable+" WHERE k = ?", key).Scan(&v); err != nil {
		return "", false
	}
	return v, true
}

type auditMetaEntry struct {
	ID         string    `json:"ID"`
	At         time.Time `json:"At"`
	Actor      string    `json:"Actor"`
	Action     string    `json:"Action"`
	EntityType string    `json:"EntityType"`
	EntityID   string    `json:"EntityID"`
	MemberID   string    `json:"MemberID"`
	MemberName string    `json:"MemberName"`
	Cause      string    `json:"Cause"`
	Needs      string    `json:"Needs"`
	Undoes     []string  `json:"Undoes"`
	Command    string    `json:"Command"`
}

func isLegacyDateOnly(command string, at time.Time) bool {
	if command != "" || at.IsZero() {
		return false
	}
	utc := at.UTC()
	return utc.Equal(dateutil.CalendarDayUTC(utc))
}

func parseAuditIndexRow(id string, data []byte) AuditIndexRow {
	var e auditMetaEntry
	if err := json.Unmarshal(data, &e); err != nil {
		// Keep corrupt rows indexable at zero time so history itself is never dropped or modified.
		zero := time.Time{}
		return AuditIndexRow{ID: id, AtSec: zero.Unix(), AtNsec: 0}
	}
	utc := e.At.UTC()
	return AuditIndexRow{
		ID:         id,
		AtSec:      utc.Unix(),
		AtNsec:     int64(utc.Nanosecond()),
		MemberID:   e.MemberID,
		MemberName: e.MemberName,
		Actor:      e.Actor,
		Command:    e.Command,
		Action:     e.Action,
		Cause:      e.Cause,
		Needs:      e.Needs,
		HasUndoes:  len(e.Undoes) > 0,
		DateOnly:   isLegacyDateOnly(e.Command, e.At),
		EntityType: e.EntityType,
		EntityID:   e.EntityID,
	}
}

func upsertAuditIndexRow(q auditExecer, row AuditIndexRow) error {
	hasUndoes := 0
	if row.HasUndoes {
		hasUndoes = 1
	}
	dateOnly := 0
	if row.DateOnly {
		dateOnly = 1
	}
	_, err := q.Exec(
		`INSERT INTO `+auditIndexTable+` (id, at_sec, at_nsec, member_id, member_name, actor, command, action, cause, needs, has_undoes, date_only, entity_type, entity_id)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		 ON CONFLICT(id) DO UPDATE SET
			at_sec = excluded.at_sec,
			at_nsec = excluded.at_nsec,
			member_id = excluded.member_id,
			member_name = excluded.member_name,
			actor = excluded.actor,
			command = excluded.command,
			action = excluded.action,
			cause = excluded.cause,
			needs = excluded.needs,
			has_undoes = excluded.has_undoes,
			date_only = excluded.date_only,
			entity_type = excluded.entity_type,
			entity_id = excluded.entity_id`,
		row.ID, row.AtSec, row.AtNsec, row.MemberID, row.MemberName, row.Actor, row.Command, row.Action, row.Cause, row.Needs, hasUndoes, dateOnly, row.EntityType, row.EntityID,
	)
	if err != nil {
		return fmt.Errorf("store: upsert audit index %q: %w", row.ID, err)
	}
	return nil
}

func upsertAuditIndexJSON(q auditExecer, id string, data []byte) error {
	return upsertAuditIndexRow(q, parseAuditIndexRow(id, data))
}

func deleteAuditIndexRow(q auditExecer, id string) error {
	if _, err := q.Exec("DELETE FROM "+auditIndexTable+" WHERE id = ?", id); err != nil {
		return fmt.Errorf("store: delete audit index %q: %w", id, err)
	}
	return nil
}

func syncAuditMetaCountsTx(tx *sql.Tx) error {
	var total int64
	var lastID string
	if err := tx.QueryRow("SELECT COUNT(*), COALESCE((SELECT id FROM audit_log ORDER BY id DESC LIMIT 1), '') FROM audit_log").Scan(&total, &lastID); err != nil {
		return fmt.Errorf("store: read audit_log summary: %w", err)
	}
	return setAuditMeta(tx, map[string]string{
		"audit_count": strconv.FormatInt(total, 10),
		"last_id":     lastID,
	})
}

func applyAuditIndexChangeTx(tx *sql.Tx, id string, after json.RawMessage) error {
	if after == nil {
		return deleteAuditIndexRow(tx, id)
	}
	return upsertAuditIndexJSON(tx, id, after)
}

func resetAuditIndexAfterLoadTx(tx *sql.Tx, entries []auditlog.Entry) error {
	if err := recreateAuditIndexTx(tx); err != nil {
		return err
	}
	if len(entries) > auditInlineThreshold {
		// Leave done=0 so large backup restores stay non-blocking and backfill in <= 50 ms chunks.
		return nil
	}
	for _, e := range entries {
		utc := e.At.UTC()
		if err := upsertAuditIndexRow(tx, AuditIndexRow{
			ID:         e.ID,
			AtSec:      utc.Unix(),
			AtNsec:     int64(utc.Nanosecond()),
			MemberID:   e.MemberID,
			MemberName: e.MemberName,
			Actor:      e.Actor,
			Command:    e.Command,
			Action:     e.Action,
			Cause:      e.Cause,
			Needs:      e.Needs,
			HasUndoes:  len(e.Undoes) > 0,
			DateOnly:   isLegacyDateOnly(e.Command, e.At),
			EntityType: e.EntityType,
			EntityID:   e.EntityID,
		}); err != nil {
			return err
		}
	}
	if err := syncAuditMetaCountsTx(tx); err != nil {
		return err
	}
	return setAuditMeta(tx, map[string]string{
		"done":  "1",
		"phase": "done",
	})
}

// AuditIndexStatus ensures the derived index exists, detects writes made by an older app version
// (comparing counts and max id), and returns its current readiness.
func (s *SQLiteStore) AuditIndexStatus(ctx context.Context) (AuditIndexStatus, error) {
	if err := s.ensureAuditIndex(ctx); err != nil {
		return AuditIndexStatus{}, err
	}
	var total, indexed int64
	var lastID string
	if err := s.db.QueryRowContext(ctx, "SELECT COUNT(*), COALESCE((SELECT id FROM audit_log ORDER BY id DESC LIMIT 1), '') FROM audit_log").Scan(&total, &lastID); err != nil {
		return AuditIndexStatus{}, fmt.Errorf("store: audit_log counts: %w", err)
	}
	if err := s.db.QueryRowContext(ctx, "SELECT COUNT(*) FROM "+auditIndexTable).Scan(&indexed); err != nil {
		return AuditIndexStatus{}, fmt.Errorf("store: audit_log_index counts: %w", err)
	}
	done, _ := getAuditMeta(s.db, "done")
	phase, _ := getAuditMeta(s.db, "phase")
	savedCount, _ := getAuditMeta(s.db, "audit_count")
	savedLast, _ := getAuditMeta(s.db, "last_id")
	cursor, _ := getAuditMeta(s.db, "backfill_id")
	if phase == "prune" {
		cursor, _ = getAuditMeta(s.db, "prune_id")
	}

	ready := done == "1" && indexed == total && savedCount == strconv.FormatInt(total, 10) && savedLast == lastID
	if done == "1" && !ready {
		// Older app version or external edit modified audit_log without updating the derived table.
		if err := setAuditMeta(s.db, map[string]string{
			"done":        "0",
			"phase":       "scan",
			"backfill_id": "",
			"prune_id":    "",
		}); err != nil {
			return AuditIndexStatus{}, err
		}
		phase = "scan"
		cursor = ""
	}
	var hasDateOnly int
	if err := s.db.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM "+auditIndexTable+" WHERE date_only = 1)").Scan(&hasDateOnly); err != nil {
		return AuditIndexStatus{}, fmt.Errorf("store: audit_log_index date_only: %w", err)
	}
	return AuditIndexStatus{
		Ready:       ready,
		Total:       total,
		Indexed:     indexed,
		HasDateOnly: hasDateOnly != 0,
		Cursor:      cursor,
		Phase:       phase,
	}, nil
}

// StepAuditIndex advances background indexing of audit_log into audit_log_index in small chunks
// bounded by budget (default 15 ms, keeping every piece under 50 ms at normal speed).
// Only O(1) meta reads run per step; full COUNT(*) validation runs when checking ready state or
// once pruning finishes.
func (s *SQLiteStore) StepAuditIndex(ctx context.Context, budget time.Duration) (AuditIndexStatus, error) {
	if budget <= 0 {
		budget = auditDefaultBudget
	}
	if err := s.ensureAuditIndex(ctx); err != nil {
		return AuditIndexStatus{}, err
	}
	doneMeta, _ := getAuditMeta(s.db, "done")
	if doneMeta == "1" {
		st, err := s.AuditIndexStatus(ctx)
		if err != nil || st.Ready {
			return st, err
		}
	}
	start := time.Now()
	finished := false
	for {
		if err := ctx.Err(); err != nil {
			phase, _ := getAuditMeta(s.db, "phase")
			cursor, _ := getAuditMeta(s.db, "backfill_id")
			if phase == "prune" {
				cursor, _ = getAuditMeta(s.db, "prune_id")
			}
			return AuditIndexStatus{Ready: false, Cursor: cursor, Phase: phase}, err
		}
		done, err := s.stepAuditIndexOnce(ctx)
		if err != nil {
			return AuditIndexStatus{}, err
		}
		if done {
			finished = true
			break
		}
		if time.Since(start) >= budget {
			break
		}
	}
	if finished {
		return s.AuditIndexStatus(ctx)
	}
	phase, _ := getAuditMeta(s.db, "phase")
	cursor, _ := getAuditMeta(s.db, "backfill_id")
	if phase == "prune" {
		cursor, _ = getAuditMeta(s.db, "prune_id")
	}
	return AuditIndexStatus{Ready: false, Cursor: cursor, Phase: phase}, nil
}

func (s *SQLiteStore) stepAuditIndexOnce(ctx context.Context) (bool, error) {
	phase, _ := getAuditMeta(s.db, "phase")
	if phase == "prune" {
		return s.stepAuditPruneOnce(ctx)
	}
	// Resume by id TEXT PRIMARY KEY so VACUUM or reopen can never renumber the cursor and skip rows.
	cursor, _ := getAuditMeta(s.db, "backfill_id")
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return false, err
	}
	defer func() { _ = tx.Rollback() }()

	var rows *sql.Rows
	if cursor == "" {
		rows, err = tx.QueryContext(ctx, "SELECT id, data FROM audit_log ORDER BY id DESC LIMIT ?", auditSubBatchSize)
	} else {
		rows, err = tx.QueryContext(ctx, "SELECT id, data FROM audit_log WHERE id < ? ORDER BY id DESC LIMIT ?", cursor, auditSubBatchSize)
	}
	if err != nil {
		return false, fmt.Errorf("store: scan audit_log for index: %w", err)
	}
	type item struct {
		id   string
		data []byte
	}
	batch := make([]item, 0, auditSubBatchSize)
	for rows.Next() {
		var id, data string
		if err := rows.Scan(&id, &data); err != nil {
			_ = rows.Close()
			return false, err
		}
		batch = append(batch, item{id: id, data: []byte(data)})
	}
	_ = rows.Close()
	if err := rows.Err(); err != nil {
		return false, err
	}
	for _, it := range batch {
		if err := upsertAuditIndexJSON(tx, it.id, it.data); err != nil {
			return false, err
		}
		cursor = it.id
	}
	if len(batch) < auditSubBatchSize {
		if err := setAuditMeta(tx, map[string]string{
			"backfill_id": cursor,
			"phase":       "prune",
			"prune_id":    "",
		}); err != nil {
			return false, err
		}
		return false, tx.Commit()
	}
	if err := setAuditMeta(tx, map[string]string{
		"backfill_id": cursor,
		"phase":       "scan",
	}); err != nil {
		return false, err
	}
	return false, tx.Commit()
}

func (s *SQLiteStore) stepAuditPruneOnce(ctx context.Context) (bool, error) {
	cursor, _ := getAuditMeta(s.db, "prune_id")
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return false, err
	}
	defer func() { _ = tx.Rollback() }()

	var rows *sql.Rows
	if cursor == "" {
		rows, err = tx.QueryContext(ctx, "SELECT id FROM "+auditIndexTable+" ORDER BY id LIMIT ?", auditSubBatchSize)
	} else {
		rows, err = tx.QueryContext(ctx, "SELECT id FROM "+auditIndexTable+" WHERE id > ? ORDER BY id LIMIT ?", cursor, auditSubBatchSize)
	}
	if err != nil {
		return false, fmt.Errorf("store: scan audit_log_index for prune: %w", err)
	}
	ids := make([]string, 0, auditSubBatchSize)
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			_ = rows.Close()
			return false, err
		}
		ids = append(ids, id)
	}
	_ = rows.Close()
	if err := rows.Err(); err != nil {
		return false, err
	}
	for _, id := range ids {
		var exists int
		if err := tx.QueryRowContext(ctx, "SELECT 1 FROM audit_log WHERE id = ?", id).Scan(&exists); err != nil {
			if _, delErr := tx.ExecContext(ctx, "DELETE FROM "+auditIndexTable+" WHERE id = ?", id); delErr != nil {
				return false, delErr
			}
		}
		cursor = id
	}
	if len(ids) < auditSubBatchSize {
		if err := syncAuditMetaCountsTx(tx); err != nil {
			return false, err
		}
		if err := setAuditMeta(tx, map[string]string{
			"prune_id": cursor,
			"phase":    "done",
			"done":     "1",
		}); err != nil {
			return false, err
		}
		return true, tx.Commit()
	}
	if err := setAuditMeta(tx, map[string]string{"prune_id": cursor}); err != nil {
		return false, err
	}
	return false, tx.Commit()
}

// AuditIndexPage returns up to limit audit entries strictly after cursor in time order
// (AtSec DESC, AtNsec DESC, ID ASC), loading only the matching audit_log JSON records.
func (s *SQLiteStore) AuditIndexPage(ctx context.Context, before *AuditCursor, limit int) ([]auditlog.Entry, *AuditCursor, bool, error) {
	return s.auditIndexPageFilter(ctx, "", before, limit)
}

// AuditIndexPageInZone returns up to limit audit entries in exact household calendar order for loc:
// timed entries ordered by instant descending, and legacy date-only entries (Command == "", 00:00Z)
// positioned at the bottom of their calendar day in loc (effSec = DayBegins(D, loc).Unix(), effNsec = -1).
func (s *SQLiteStore) AuditIndexPageInZone(ctx context.Context, loc *time.Location, before *AuditCursor, limit int) ([]auditlog.Entry, *AuditCursor, bool, error) {
	if limit < 1 {
		limit = 50
	}
	if err := s.ensureAuditIndex(ctx); err != nil {
		return nil, nil, false, err
	}
	var hasDateOnly int
	if err := s.db.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM "+auditIndexTable+" WHERE date_only = 1)").Scan(&hasDateOnly); err != nil {
		return nil, nil, false, fmt.Errorf("store: check date_only: %w", err)
	}
	if hasDateOnly == 0 {
		return s.auditIndexPageFilter(ctx, "", before, limit)
	}
	if loc == nil {
		loc = time.UTC
	}
	timed, _, timedMore, err := s.auditIndexPageFilter(ctx, "idx.date_only = 0", before, limit)
	if err != nil {
		return nil, nil, false, err
	}
	dateEntries, dateMore, err := s.auditIndexDateOnlyPage(ctx, loc, before, limit)
	if err != nil {
		return nil, nil, false, err
	}
	return mergeZonePages(timed, timedMore, dateEntries, dateMore, loc, limit)
}

func (s *SQLiteStore) auditIndexPageFilter(ctx context.Context, extraWhere string, before *AuditCursor, limit int) ([]auditlog.Entry, *AuditCursor, bool, error) {
	if limit < 1 {
		limit = 50
	}
	if err := s.ensureAuditIndex(ctx); err != nil {
		return nil, nil, false, err
	}
	where := ""
	var args []any
	if extraWhere != "" {
		where = "WHERE " + extraWhere
	}
	if before != nil {
		cond := "(idx.at_sec < ? OR (idx.at_sec = ? AND (idx.at_nsec < ? OR (idx.at_nsec = ? AND idx.id > ?))))"
		if where == "" {
			where = "WHERE " + cond
		} else {
			where += " AND " + cond
		}
		args = append(args, before.AtSec, before.AtSec, before.AtNsec, before.AtNsec, before.ID)
	}
	args = append(args, limit+1)
	rows, err := s.db.QueryContext(ctx,
		`SELECT idx.id, idx.at_sec, idx.at_nsec, log.data
		 FROM `+auditIndexTable+` idx
		 JOIN audit_log log ON log.id = idx.id
		 `+where+`
		 ORDER BY idx.at_sec DESC, idx.at_nsec DESC, idx.id ASC
		 LIMIT ?`,
		args...,
	)
	if err != nil {
		return nil, nil, false, fmt.Errorf("store: read audit index page: %w", err)
	}
	defer rows.Close()
	out := make([]auditlog.Entry, 0, limit+1)
	cursors := make([]AuditCursor, 0, limit+1)
	for rows.Next() {
		var id, data string
		var sec, nsec int64
		if err := rows.Scan(&id, &sec, &nsec, &data); err != nil {
			return nil, nil, false, err
		}
		var e auditlog.Entry
		if err := json.Unmarshal([]byte(data), &e); err != nil {
			return nil, nil, false, fmt.Errorf("store: decode audit_log %q: %w", id, err)
		}
		out = append(out, e)
		cursors = append(cursors, AuditCursor{AtSec: sec, AtNsec: nsec, ID: id})
	}
	if err := rows.Err(); err != nil {
		return nil, nil, false, err
	}
	hasMore := len(out) > limit
	if hasMore {
		out = out[:limit]
		cursors = cursors[:limit]
	}
	var next *AuditCursor
	if len(cursors) > 0 {
		last := cursors[len(cursors)-1]
		next = &last
	}
	return out, next, hasMore, nil
}

func localDateOnlyCursor(e auditlog.Entry, loc *time.Location) AuditCursor {
	d := e.At.UTC()
	begins := dateutil.DayBegins(time.Date(d.Year(), d.Month(), d.Day(), 12, 0, 0, 0, loc), 0)
	return AuditCursor{AtSec: begins.UTC().Unix(), AtNsec: -1, ID: e.ID}
}

func cursorAfter(a, b AuditCursor) bool {
	if a.AtSec != b.AtSec {
		return a.AtSec > b.AtSec
	}
	if a.AtNsec != b.AtNsec {
		return a.AtNsec > b.AtNsec
	}
	return a.ID < b.ID
}

func (s *SQLiteStore) auditIndexDateOnlyPage(ctx context.Context, loc *time.Location, before *AuditCursor, limit int) ([]auditlog.Entry, bool, error) {
	var rows *sql.Rows
	var err error
	if before == nil {
		rows, err = s.db.QueryContext(ctx,
			`SELECT log.id, log.data FROM `+auditIndexTable+` idx
			 JOIN audit_log log ON log.id = idx.id
			 WHERE idx.date_only = 1
			 ORDER BY idx.at_sec DESC, idx.id ASC
			 LIMIT ?`,
			limit+1,
		)
	} else {
		// Any timezone offset is within +/- 14 hours, so at_sec <= before.AtSec + 86400 covers all
		// date-only rows that could fall at or after before in loc.
		rows, err = s.db.QueryContext(ctx,
			`SELECT log.id, log.data FROM `+auditIndexTable+` idx
			 JOIN audit_log log ON log.id = idx.id
			 WHERE idx.date_only = 1 AND idx.at_sec <= ?
			 ORDER BY idx.at_sec DESC, idx.id ASC`,
			before.AtSec+86400,
		)
	}
	if err != nil {
		return nil, false, fmt.Errorf("store: read date-only audit rows: %w", err)
	}
	defer rows.Close()
	out := make([]auditlog.Entry, 0, limit+1)
	for rows.Next() {
		var id, data string
		if err := rows.Scan(&id, &data); err != nil {
			return nil, false, err
		}
		var e auditlog.Entry
		if err := json.Unmarshal([]byte(data), &e); err != nil {
			return nil, false, fmt.Errorf("store: decode audit_log %q: %w", id, err)
		}
		if before != nil && !cursorAfter(*before, localDateOnlyCursor(e, loc)) {
			continue
		}
		out = append(out, e)
		if len(out) > limit {
			break
		}
	}
	if err := rows.Err(); err != nil {
		return nil, false, err
	}
	hasMore := len(out) > limit
	if hasMore {
		out = out[:limit]
	}
	return out, hasMore, nil
}

func mergeZonePages(timed []auditlog.Entry, timedMore bool, dated []auditlog.Entry, datedMore bool, loc *time.Location, limit int) ([]auditlog.Entry, *AuditCursor, bool, error) {
	out := make([]auditlog.Entry, 0, limit)
	var lastCur AuditCursor
	i, j := 0, 0
	for len(out) < limit && (i < len(timed) || j < len(dated)) {
		takeTimed := false
		var cur AuditCursor
		switch {
		case i >= len(timed):
			cur = localDateOnlyCursor(dated[j], loc)
		case j >= len(dated):
			takeTimed = true
			utc := timed[i].At.UTC()
			cur = AuditCursor{AtSec: utc.Unix(), AtNsec: int64(utc.Nanosecond()), ID: timed[i].ID}
		default:
			utc := timed[i].At.UTC()
			tc := AuditCursor{AtSec: utc.Unix(), AtNsec: int64(utc.Nanosecond()), ID: timed[i].ID}
			dc := localDateOnlyCursor(dated[j], loc)
			if cursorAfter(tc, dc) {
				takeTimed, cur = true, tc
			} else {
				cur = dc
			}
		}
		if takeTimed {
			out = append(out, timed[i])
			i++
		} else {
			out = append(out, dated[j])
			j++
		}
		lastCur = cur
	}
	hasMore := i < len(timed) || j < len(dated) || timedMore || datedMore
	var next *AuditCursor
	if len(out) > 0 {
		next = &lastCur
	}
	return out, next, hasMore, nil
}

// AuditIndexTrail returns every reversal entry in the history together with any off-page entries
// referenced by Undoes chains from page, so an indexed page has exact Standing and reversal origins.
func (s *SQLiteStore) AuditIndexTrail(ctx context.Context, page []auditlog.Entry) ([]auditlog.Entry, error) {
	if err := s.ensureAuditIndex(ctx); err != nil {
		return nil, err
	}
	rows, err := s.db.QueryContext(ctx,
		`SELECT log.id, log.data
		 FROM `+auditIndexTable+` idx
		 JOIN audit_log log ON log.id = idx.id
		 WHERE idx.has_undoes = 1`,
	)
	if err != nil {
		return nil, fmt.Errorf("store: read audit index reversals: %w", err)
	}
	defer rows.Close()
	byID := make(map[string]auditlog.Entry, len(page))
	for _, e := range page {
		byID[e.ID] = e
	}
	var extra []auditlog.Entry
	for rows.Next() {
		var id, data string
		if err := rows.Scan(&id, &data); err != nil {
			return nil, err
		}
		var e auditlog.Entry
		if err := json.Unmarshal([]byte(data), &e); err != nil {
			return nil, fmt.Errorf("store: decode audit_log %q: %w", id, err)
		}
		if _, seen := byID[e.ID]; !seen {
			extra = append(extra, e)
		}
		byID[e.ID] = e
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	// Collect any off-page entries referenced by reversals on the current page.
	var missing []string
	queued := map[string]bool{}
	walk := make([]auditlog.Entry, 0, len(page))
	for _, e := range page {
		if len(e.Undoes) > 0 {
			walk = append(walk, e)
		}
	}
	for len(walk) > 0 {
		cur := walk[0]
		walk = walk[1:]
		for _, targetID := range cur.Undoes {
			if target, ok := byID[targetID]; ok {
				if len(target.Undoes) > 0 && !queued[targetID] {
					queued[targetID] = true
					walk = append(walk, target)
				}
				continue
			}
			if !queued[targetID] {
				queued[targetID] = true
				missing = append(missing, targetID)
			}
		}
	}
	if len(missing) > 0 {
		loaded, _, err := s.GetRecords(ctx, "audit_log", missing)
		if err != nil {
			return nil, fmt.Errorf("store: read audit trail targets: %w", err)
		}
		for _, rec := range loaded {
			var e auditlog.Entry
			if err := json.Unmarshal(rec.Data, &e); err != nil {
				return nil, fmt.Errorf("store: decode audit_log %q: %w", rec.ID, err)
			}
			if _, seen := byID[e.ID]; !seen {
				extra = append(extra, e)
				byID[e.ID] = e
			}
		}
	}
	// Also load any later entries on the same entities so field reconstruction matches full scan.
	if err := s.appendLaterEntityEntries(ctx, page, byID, &extra); err != nil {
		return nil, err
	}
	return extra, nil
}

func (s *SQLiteStore) appendLaterEntityEntries(ctx context.Context, page []auditlog.Entry, byID map[string]auditlog.Entry, extra *[]auditlog.Entry) error {
	var ids []string
	seenEntity := map[string]bool{}
	for _, e := range page {
		if e.EntityID != "" && !seenEntity[e.EntityID] {
			seenEntity[e.EntityID] = true
			ids = append(ids, e.EntityID)
		}
		for _, ch := range e.Changes {
			if ch.ID != "" && !seenEntity[ch.ID] {
				seenEntity[ch.ID] = true
				ids = append(ids, ch.ID)
			}
		}
	}
	if len(ids) == 0 {
		return nil
	}
	for start := 0; start < len(ids); start += 200 {
		chunk := ids[start:min(start+200, len(ids))]
		args := make([]any, len(chunk))
		place := make([]byte, 0, len(chunk)*2)
		for i, id := range chunk {
			if i > 0 {
				place = append(place, ',')
			}
			place = append(place, '?')
			args[i] = id
		}
		rows, err := s.db.QueryContext(ctx,
			`SELECT log.id, log.data FROM `+auditIndexTable+` idx
			 JOIN audit_log log ON log.id = idx.id
			 WHERE idx.entity_id IN (`+string(place)+`)`,
			args...,
		)
		if err != nil {
			return fmt.Errorf("store: read audit entity history: %w", err)
		}
		for rows.Next() {
			var id, data string
			if err := rows.Scan(&id, &data); err != nil {
				_ = rows.Close()
				return err
			}
			if _, seen := byID[id]; seen {
				continue
			}
			var e auditlog.Entry
			if err := json.Unmarshal([]byte(data), &e); err != nil {
				_ = rows.Close()
				return fmt.Errorf("store: decode audit_log %q: %w", id, err)
			}
			*extra = append(*extra, e)
			byID[e.ID] = e
		}
		_ = rows.Close()
		if err := rows.Err(); err != nil {
			return err
		}
	}
	return nil
}

// AuditIndexCounts computes exact total count and per-day metadata rows directly from
// audit_log_index without loading full audit_log JSON blobs.
func (s *SQLiteStore) AuditIndexCounts(ctx context.Context, days []AuditDayRange) (AuditIndexCounts, error) {
	if err := s.ensureAuditIndex(ctx); err != nil {
		return AuditIndexCounts{}, err
	}
	var total int
	if err := s.db.QueryRowContext(ctx, "SELECT COUNT(*) FROM "+auditIndexTable).Scan(&total); err != nil {
		return AuditIndexCounts{}, fmt.Errorf("store: count audit index: %w", err)
	}
	out := AuditIndexCounts{Total: total, Days: make([]AuditDayCount, len(days))}
	if len(days) == 0 {
		return out, nil
	}
	for i, d := range days {
		var rows *sql.Rows
		var err error
		if d.HasDate {
			rows, err = s.db.QueryContext(ctx,
				`SELECT member_id, member_name, actor, command, action, cause, needs, has_undoes, COUNT(*)
				 FROM `+auditIndexTable+`
				 WHERE (date_only = 0 AND at_sec >= ? AND at_sec < ?)
				    OR (date_only = 1 AND at_sec = ?)
				 GROUP BY member_id, member_name, actor, command, action, cause, needs, has_undoes`,
				d.StartSec, d.EndSec, d.DateSec,
			)
		} else {
			rows, err = s.db.QueryContext(ctx,
				`SELECT member_id, member_name, actor, command, action, cause, needs, has_undoes, COUNT(*)
				 FROM `+auditIndexTable+`
				 WHERE at_sec >= ? AND at_sec < ?
				 GROUP BY member_id, member_name, actor, command, action, cause, needs, has_undoes`,
				d.StartSec, d.EndSec,
			)
		}
		if err != nil {
			return AuditIndexCounts{}, fmt.Errorf("store: query audit index day %d: %w", i, err)
		}
		for rows.Next() {
			var r AuditIndexRow
			var hasUndoes int
			if err := rows.Scan(&r.MemberID, &r.MemberName, &r.Actor, &r.Command, &r.Action, &r.Cause, &r.Needs, &hasUndoes, &r.Count); err != nil {
				_ = rows.Close()
				return AuditIndexCounts{}, err
			}
			r.HasUndoes = hasUndoes != 0
			r.AtSec = d.StartSec
			out.Days[i].Count += r.Count
			out.Days[i].Rows = append(out.Days[i].Rows, r)
		}
		_ = rows.Close()
		if err := rows.Err(); err != nil {
			return AuditIndexCounts{}, err
		}
	}
	return out, nil
}

// DropAuditIndex drops the derived audit_log_index tables without touching audit_log.
func (s *SQLiteStore) DropAuditIndex(ctx context.Context) error {
	s.setupMu.Lock()
	defer s.setupMu.Unlock()
	s.auditIndexChecked = false
	if _, err := s.db.ExecContext(ctx, "DROP TABLE IF EXISTS "+auditIndexTable); err != nil {
		return err
	}
	_, err := s.db.ExecContext(ctx, "DROP TABLE IF EXISTS "+auditIndexMetaTable)
	return err
}
