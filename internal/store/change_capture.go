// SPDX-License-Identifier: MIT

package store

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
)

const changeJournalTable = "store_change_journal"

// ErrCaptureExpired prevents a consumer from silently skipping pruned history.
var ErrCaptureExpired = errors.New("store: change capture cursor has expired")

// RecordChange is an exact transition of one stored record. Nil Before or After
// denotes absence; KV values are JSON strings. It never contains device keys.
type RecordChange struct {
	Table  string          `json:"table"`
	ID     string          `json:"id"`
	Before json.RawMessage `json:"before,omitempty"`
	After  json.RawMessage `json:"after,omitempty"`
}

// CoalesceChanges retains the first before-image and final after-image of each
// record in a capture. Net no-ops disappear; first-touch order remains stable.
// It never mutates the input and retains the immutable JSON row bytes.
func CoalesceChanges(changes []RecordChange) []RecordChange {
	type key struct{ table, id string }
	indexes := map[key]int{}
	var records []RecordChange
	for _, change := range changes {
		k := key{change.Table, change.ID}
		if index, found := indexes[k]; found {
			records[index].After = change.After
			continue
		}
		indexes[k] = len(records)
		records = append(records, change)
	}
	kept := records[:0]
	for _, record := range records {
		if !bytes.Equal(record.Before, record.After) {
			kept = append(kept, record)
		}
	}
	return kept
}

// ChangePage is a bounded, immutable part of a revision-bound change capture.
// Through advances even across no-op transitions. A caller must retain its
// starting cursor until every page through Target has committed durably.
type ChangePage struct {
	Through uint64
	Target  uint64
	Changes []RecordChange
}

type recordTable struct {
	name, key, value string
}

func recordTables() []recordTable {
	names := append(schemaTableNames(), "debt_payment_links", "debt_payee_rules")
	tables := make([]recordTable, 0, len(names)+1)
	for _, name := range names {
		t := recordTable{name: name, key: "id", value: "data"}
		if name == "appkv" || name == "settingskv" {
			t.key, t.value = "k", "json_quote(v)"
		}
		tables = append(tables, t)
	}
	return append(tables, recordTable{name: "debt_payment_link_txns", key: "json_array(link_id,txn_id)", value: "json_array(link_id,txn_id)"})
}

func qualified(expression, prefix string) string {
	switch expression {
	case "json_quote(v)":
		return "json_quote(" + prefix + ".v)"
	case "json_array(link_id,txn_id)":
		return "json_array(" + prefix + ".link_id," + prefix + ".txn_id)"
	default:
		return prefix + "." + expression
	}
}

var allRecordTables = sync.OnceValue(recordTables)

var recordTableByName = sync.OnceValue(func() map[string]recordTable {
	tables := allRecordTables()
	out := make(map[string]recordTable, len(tables))
	for _, t := range tables {
		out[t.name] = t
	}
	return out
})

func tableCaptureSQL(table recordTable) string {
	var b strings.Builder
	for _, operation := range []string{"INSERT", "UPDATE", "DELETE"} {
		before, after, key := "NULL", "NULL", qualified(table.key, "NEW")
		if operation != "INSERT" {
			before = qualified(table.value, "OLD")
		}
		if operation != "DELETE" {
			after = qualified(table.value, "NEW")
		} else {
			key = qualified(table.key, "OLD")
		}
		when := ""
		if operation == "UPDATE" {
			when = " WHEN " + before + " IS NOT " + after
		}
		fmt.Fprintf(&b, `CREATE TEMP TRIGGER IF NOT EXISTS capture_%s_%s AFTER %s ON %s%s
 BEGIN INSERT INTO store_change_journal(table_name,record_id,before_value,after_value)
 VALUES('%s',%s,%s,%s); END;
`, table.name, operation, operation, table.name, when, table.name, key, before, after)
	}
	return b.String()
}

func (s *SQLiteStore) installTableCapture(table recordTable) error {
	if _, err := s.db.Exec(tableCaptureSQL(table)); err != nil {
		return fmt.Errorf("store: capture %s: %w", table.name, err)
	}
	return nil
}

// ChangeCursor returns this store's committed high-water sequence. Unlike Rev,
// it is local to this store and includes every SQL mutation and batch receipt.
func (s *SQLiteStore) ChangeCursor() (uint64, error) {
	var at uint64
	err := s.reading(context.Background(), func(_ *sql.Conn, cursor uint64) error {
		at = cursor
		return nil
	})
	return at, err
}

// ChangesSince returns every change after the given place, oldest first, and the place up to which it
// read. Later writes belong to the next call.
func (s *SQLiteStore) ChangesSince(after uint64) (uint64, []RecordChange, error) {
	target, err := s.ChangeCursor()
	if err != nil {
		return 0, nil, err
	}
	changes, err := s.changesBetween(after, target)
	if err != nil {
		return 0, nil, err
	}
	return target, changes, nil
}

func (s *SQLiteStore) changesBetween(after, target uint64) ([]RecordChange, error) {
	var changes []RecordChange
	for after < target {
		page, err := s.CaptureChanges(after, target, 128)
		if err != nil {
			return nil, err
		}
		changes = append(changes, page.Changes...)
		after = page.Through
	}
	return changes, nil
}

// ChangeGroup is changes that belong together, up to a place among all changes.
type ChangeGroup struct {
	Through uint64
	Changes []RecordChange
	// Committed is set for the changes of one CommitAt. Otherwise they are everything that was
	// written in between, however many edits that was.
	Committed bool
	// FollowsUp is set for changes that MarkFollowUps marked.
	FollowsUp bool
}

// JoinEdits puts an edit back together that a commit split in two, where aside reports the commit to be
// no step: an old setting that moved in because the edit read it. The commit goes before the edit then,
// without a place among the changes, because the edit began before it. That needs both to be about other
// records. The order of what changes a record never changes.
func JoinEdits(groups []ChangeGroup, aside func(ChangeGroup) bool) []ChangeGroup {
	var out []ChangeGroup
	for _, group := range groups {
		begin := len(out) - 1
		for begin >= 0 && aside(out[begin]) && !shareRecord(out[begin], group) {
			begin--
		}
		if group.Committed || begin < 0 || begin == len(out)-1 || out[begin].Committed || out[begin].FollowsUp != group.FollowsUp ||
			slices.ContainsFunc(out[begin+1:], func(between ChangeGroup) bool { return shareRecord(out[begin], between) }) {
			out = append(out, group)
			continue
		}
		edit := group
		edit.Changes = slices.Concat(out[begin].Changes, group.Changes)
		between := slices.Clone(out[begin+1:])
		for i := range between {
			between[i].Through = 0
		}
		out = append(append(out[:begin], between...), edit)
	}
	return out
}

func shareRecord(a, b ChangeGroup) bool {
	return slices.ContainsFunc(a.Changes, func(one RecordChange) bool {
		return slices.ContainsFunc(b.Changes, func(other RecordChange) bool { return one.Table == other.Table && one.ID == other.ID })
	})
}

// MarkFollowUps notes that everything written after the given place up to now was the app's own work
// that followed from the change before it. After an error they are changes like any other.
func (s *SQLiteStore) MarkFollowUps(after uint64) error {
	through, err := s.ChangeCursor()
	if err != nil || through <= after {
		return err
	}
	s.commitsMu.Lock()
	defer s.commitsMu.Unlock()
	s.followUps = append(s.followUps, commitRange{after, through})
	return nil
}

// ChangeGroups returns what ChangesSince returns, with every CommitAt by itself.
func (s *SQLiteStore) ChangeGroups(after uint64) (uint64, []ChangeGroup, error) {
	target, err := s.ChangeCursor()
	if err != nil {
		return 0, nil, err
	}
	s.commitsMu.Lock()
	commits, followUps := slices.Clone(s.commits), slices.Clone(s.followUps)
	s.commitsMu.Unlock()
	var groups []ChangeGroup
	one := func(through uint64, committed bool) error {
		if through <= after {
			return nil
		}
		changes, err := s.changesBetween(after, through)
		if err == nil && len(changes) > 0 {
			follows := slices.ContainsFunc(followUps, func(r commitRange) bool { return r.after <= after && through <= r.through })
			groups = append(groups, ChangeGroup{Through: through, Changes: changes, Committed: committed, FollowsUp: follows})
		}
		after = through
		return err
	}
	add := func(through uint64, committed bool) error {
		if !committed { // what follows up and what does not are no group together
			for _, edge := range edges(followUps, after, through) {
				if err := one(edge, false); err != nil {
					return err
				}
			}
		}
		return one(through, committed)
	}
	for _, commit := range commits {
		if commit.after < after || commit.through > target {
			continue
		}
		if err := errors.Join(add(commit.after, false), add(commit.through, true)); err != nil {
			return 0, nil, err
		}
	}
	return target, groups, add(target, false)
}

// commitRange is where changes that belong together lie among all changes.
type commitRange struct{ after, through uint64 }

// edges returns where ranges begin and end between two places, in order.
func edges(ranges []commitRange, after, through uint64) []uint64 {
	var out []uint64
	for _, r := range ranges {
		for _, edge := range []uint64{r.after, r.through} {
			if after < edge && edge < through {
				out = append(out, edge)
			}
		}
	}
	slices.Sort(out)
	return out
}

// CaptureChanges reads at most limit transitions after after, never beyond the
// caller's fixed target. Writes arriving between pages belong to a later capture.
// Triggers participate in the originating SQL transaction, so rolled-back rows
// and half-written batches can never enter a capture.
func (s *SQLiteStore) CaptureChanges(after, target uint64, limit int) (ChangePage, error) {
	page := ChangePage{Through: after, Target: target}
	if limit <= 0 || target < after {
		return page, fmt.Errorf("store: invalid change capture range or limit")
	}
	tx, err := s.db.Begin()
	if err != nil {
		return page, fmt.Errorf("store: begin capture page: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	var high, pruned uint64
	if err := tx.QueryRow("SELECT COALESCE((SELECT seq FROM temp.sqlite_sequence WHERE name=?),0),pruned FROM store_capture_meta", changeJournalTable).Scan(&high, &pruned); err != nil {
		return page, err
	}
	if after < pruned {
		return page, ErrCaptureExpired
	}
	if target > high {
		return page, fmt.Errorf("store: capture target exceeds committed history")
	}
	rows, err := tx.Query(`SELECT seq, table_name, record_id, before_value, after_value
 FROM store_change_journal WHERE seq > ? AND seq <= ? ORDER BY seq LIMIT ?`, after, target, limit)
	if err != nil {
		return page, fmt.Errorf("store: read change capture: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var c RecordChange
		var before, after sql.NullString
		if err := rows.Scan(&page.Through, &c.Table, &c.ID, &before, &after); err != nil {
			return page, fmt.Errorf("store: decode change capture: %w", err)
		}
		if before.Valid {
			c.Before = json.RawMessage(before.String)
		}
		if after.Valid {
			c.After = json.RawMessage(after.String)
		}
		if c.Table == "settings" {
			c.Before, err = redactRecordSettings(c.Before)
			if err == nil {
				c.After, err = redactRecordSettings(c.After)
			}
			if err != nil {
				return page, err
			}
		}
		page.Changes = append(page.Changes, c)
	}
	if err := rows.Err(); err != nil {
		return page, fmt.Errorf("store: iterate change capture: %w", err)
	}
	if len(page.Changes) < limit {
		page.Through = target
	}
	return page, nil
}

func redactRecordSettings(raw json.RawMessage) (json.RawMessage, error) {
	if raw == nil {
		return nil, nil
	}
	var settings Settings
	if err := json.Unmarshal(raw, &settings); err != nil {
		return nil, fmt.Errorf("store: decode captured settings: %w", err)
	}
	settings.OpenAIKey = ""
	return json.Marshal(settings)
}

// PruneChanges releases acknowledged capture history. Never call it before the
// durable commit callback, or while an older undo/capture consumer still needs it.
func (s *SQLiteStore) PruneChanges(through uint64) error {
	tx, err := s.db.Begin()
	if err != nil {
		return fmt.Errorf("store: begin capture pruning: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	var high uint64
	if err := tx.QueryRow("SELECT COALESCE((SELECT seq FROM temp.sqlite_sequence WHERE name=?),0)", changeJournalTable).Scan(&high); err != nil {
		return err
	}
	if through > high {
		return fmt.Errorf("store: cannot prune uncommitted capture history")
	}
	if _, err := tx.Exec("DELETE FROM store_change_journal WHERE seq<=?", through); err != nil {
		return fmt.Errorf("store: prune change capture: %w", err)
	}
	if _, err := tx.Exec("UPDATE store_capture_meta SET pruned=MAX(pruned,?)", through); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("store: commit capture pruning: %w", err)
	}
	s.commitsMu.Lock()
	defer s.commitsMu.Unlock()
	old := func(r commitRange) bool { return r.through <= through }
	s.commits, s.followUps = slices.DeleteFunc(s.commits, old), slices.DeleteFunc(s.followUps, old)
	return nil
}

// ReplayChanges applies an authenticated, ordered capture atomically. Table names
// are checked against the schema allowlist. Replay itself is captured, allowing
// imports/sync/undo to use the same persistence path as ordinary edits.
func (s *SQLiteStore) ReplayChanges(changes []RecordChange) error {
	_, err := s.commitChanges(context.Background(), changes, replayOptions{})
	return err
}

// ReplayChangesExpected refuses to overwrite a record whose current value no
// longer matches Before. Undo uses this guard to preserve intervening edits.
func (s *SQLiteStore) ReplayChangesExpected(changes []RecordChange) error {
	_, err := s.commitChanges(context.Background(), changes, replayOptions{expected: true})
	return err
}

// replayOptions selects how strictly a set of changes is checked before it is written.
type replayOptions struct {
	expected bool   // every record must still equal its Before value
	atCursor bool   // the change cursor must still equal base
	base     uint64 // the cursor the changes were planned against
	whole    bool   // they turn this household into another, whose units count
	foreign  bool   // they come from elsewhere and were written with units
	units    currency.Units
}

// commitChanges writes changes in one transaction and returns the change cursor after the write.
func (s *SQLiteStore) commitChanges(ctx context.Context, changes []RecordChange, options replayOptions) (uint64, error) {
	if len(changes) == 0 {
		return s.ChangeCursor()
	}
	if err := s.ensureDebtPaymentSchema(); err != nil {
		return 0, err
	}
	if slices.ContainsFunc(changes, func(c RecordChange) bool { return c.Table == "audit_log" }) {
		if err := s.ensureAuditIndex(ctx); err != nil {
			return 0, err
		}
	}
	tables := recordTableByName()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, fmt.Errorf("store: begin replay: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	if options.atCursor {
		current, err := changeCursor(ctx, tx)
		if err != nil {
			return 0, err
		}
		if current != options.base {
			return 0, ErrStaleCommit
		}
	}
	var first currency.Units
	if options.foreign {
		if first, err = meet(ctx, tx, changes, options.units); err != nil {
			return 0, err
		}
	}
	touchedAudit := false
	for _, c := range changes {
		table, ok := tables[c.Table]
		if !ok || (c.ID == "" && c.Table != "appkv" && c.Table != "settingskv") || (c.After != nil && !json.Valid(c.After)) {
			return 0, fmt.Errorf("store: invalid replay record %q/%q", c.Table, c.ID)
		}
		if options.expected {
			var current string
			var readErr error
			if c.Table == "appkv" || c.Table == "settingskv" {
				readErr = tx.QueryRow("SELECT json_quote(v) FROM "+table.name+" WHERE k=?", c.ID).Scan(&current)
			} else if c.Table == "debt_payment_link_txns" {
				return 0, fmt.Errorf("store: membership cannot be independently undone")
			} else {
				readErr = tx.QueryRow("SELECT data FROM "+table.name+" WHERE id=?", c.ID).Scan(&current)
			}
			if readErr != nil && readErr != sql.ErrNoRows {
				return 0, fmt.Errorf("store: read expected replay value: %w", readErr)
			}
			raw := json.RawMessage(current)
			if c.Table == "settings" && readErr == nil {
				raw, err = redactRecordSettings(raw)
				if err != nil {
					return 0, err
				}
			}
			var compactCurrent, compactBefore bytes.Buffer
			if len(raw) > 0 {
				_ = json.Compact(&compactCurrent, raw)
			}
			if len(c.Before) > 0 {
				_ = json.Compact(&compactBefore, c.Before)
			}
			if (readErr == sql.ErrNoRows) != (c.Before == nil) || !bytes.Equal(compactCurrent.Bytes(), compactBefore.Bytes()) {
				return 0, fmt.Errorf("store: %s/%s changed since this undo point; it was not overwritten", c.Table, c.ID)
			}
		}
		if c.Table == "settings" {
			prior, err := savedSettings(tx)
			if err != nil {
				return 0, err
			}
			var next Settings
			if c.After != nil {
				if err := json.Unmarshal(c.After, &next); err != nil {
					return 0, err
				}
				next.OpenAIKey = prior.OpenAIKey
			}
			if !options.whole {
				next.TwoDecimals = prior.TwoDecimals.With(next.TwoDecimals...)
			}
			if c.After != nil || len(next.TwoDecimals) > 0 {
				if c.After, err = json.Marshal(next); err != nil {
					return 0, err
				}
			}
		}

		switch c.Table {
		case "appkv", "settingskv":
			if c.After == nil {
				_, err = tx.Exec("DELETE FROM "+table.name+" WHERE k = ?", c.ID)
			} else {
				var value string
				if err = json.Unmarshal(c.After, &value); err == nil {
					_, err = tx.Exec("INSERT INTO "+table.name+"(k,v) VALUES(?,?) ON CONFLICT(k) DO UPDATE SET v=excluded.v", c.ID, value)
				}
			}
		case "debt_payment_link_txns":
			var keys []string
			if err = json.Unmarshal([]byte(c.ID), &keys); err != nil || len(keys) != 2 {
				return 0, fmt.Errorf("store: invalid debt-payment replay key")
			}
			if c.After == nil {
				_, err = tx.Exec("DELETE FROM debt_payment_link_txns WHERE link_id=? AND txn_id=?", keys[0], keys[1])
			} else {
				_, err = tx.Exec("INSERT OR IGNORE INTO debt_payment_link_txns(link_id,txn_id) VALUES(?,?)", keys[0], keys[1])
			}
		default:
			if c.After == nil {
				_, err = tx.Exec("DELETE FROM "+table.name+" WHERE id = ?", c.ID)
			} else {
				_, err = tx.Exec("INSERT INTO "+table.name+"(id,data) VALUES(?,?) ON CONFLICT(id) DO UPDATE SET data=excluded.data", c.ID, string(c.After))
			}
		}
		if err != nil {
			return 0, fmt.Errorf("store: replay %s/%s: %w", c.Table, c.ID, err)
		}
		if c.Table == "audit_log" {
			touchedAudit = true
			if err := applyAuditIndexChangeTx(tx, c.ID, c.After); err != nil {
				return 0, err
			}
		}
		if c.Table == "debt_payment_links" && c.After != nil {
			var link domain.DebtPaymentLink
			if err := json.Unmarshal(c.After, &link); err != nil {
				return 0, err
			}
			if _, err := tx.Exec("DELETE FROM debt_payment_link_txns WHERE link_id=?", c.ID); err != nil {
				return 0, err
			}
			for _, txnID := range link.TransactionIDs {
				if _, err := tx.Exec("INSERT INTO debt_payment_link_txns(link_id,txn_id) VALUES(?,?)", c.ID, txnID); err != nil {
					return 0, err
				}
			}
		}
	}
	if touchedAudit {
		if done, _ := getAuditMeta(tx, "done"); done == "1" {
			if err := syncAuditMetaCountsTx(tx); err != nil {
				return 0, err
			}
		}
	}
	if err := keepTwo(tx, first); err != nil {
		return 0, err
	}
	cursor, err := changeCursor(ctx, tx)
	if err != nil {
		return 0, err
	}
	if err := tx.Commit(); err != nil {
		return 0, fmt.Errorf("store: commit replay: %w", err)
	}
	if len(first) > 0 || slices.ContainsFunc(changes, func(c RecordChange) bool { return c.Table == "settings" }) {
		s.tellUnits()
	}
	s.markMutation()
	return cursor, nil
}
