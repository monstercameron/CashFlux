// SPDX-License-Identifier: MIT

package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
)

// ErrStaleCommit reports that the dataset changed after the caller read it. Nothing was written.
var ErrStaleCommit = errors.New("store: the data changed after it was read")

// RawRecord is one stored record in its JSON form. Key-value records hold a JSON string.
type RawRecord struct {
	ID   string
	Data json.RawMessage
}

// ListRecords returns every record of a table ordered by id, together with the change cursor the
// rows belong to. Both are read in one transaction. Device credentials are blanked.
func (s *SQLiteStore) ListRecords(ctx context.Context, name string) ([]RawRecord, uint64, error) {
	table, err := s.recordTable(name)
	if err != nil {
		return nil, 0, err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, 0, fmt.Errorf("store: begin reading %s: %w", name, err)
	}
	defer func() { _ = tx.Rollback() }()
	cursor, err := changeCursor(tx)
	if err != nil {
		return nil, 0, err
	}
	rows, err := tx.QueryContext(ctx, "SELECT "+table.key+","+table.value+" FROM "+table.name+" ORDER BY "+table.key)
	if err != nil {
		return nil, 0, fmt.Errorf("store: read %s: %w", name, err)
	}
	defer rows.Close()
	var out []RawRecord
	for rows.Next() {
		record, err := scanRecord(name, rows)
		if err != nil {
			return nil, 0, err
		}
		out = append(out, record)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, fmt.Errorf("store: read %s: %w", name, err)
	}
	return out, cursor, nil
}

// ListRecordsPage returns up to limit records strictly after afterID ordered by id,
// together with the change cursor and whether more records remain.
func (s *SQLiteStore) ListRecordsPage(ctx context.Context, name, afterID string, limit int) ([]RawRecord, uint64, bool, error) {
	if limit < 1 {
		return nil, 0, false, fmt.Errorf("store: invalid page limit %d", limit)
	}
	table, err := s.recordTable(name)
	if err != nil {
		return nil, 0, false, err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, 0, false, fmt.Errorf("store: begin reading %s: %w", name, err)
	}
	defer func() { _ = tx.Rollback() }()
	cursor, err := changeCursor(tx)
	if err != nil {
		return nil, 0, false, err
	}
	var rows *sql.Rows
	if afterID == "" {
		rows, err = tx.QueryContext(ctx, "SELECT "+table.key+","+table.value+" FROM "+table.name+" ORDER BY "+table.key+" LIMIT ?", limit+1)
	} else {
		rows, err = tx.QueryContext(ctx, "SELECT "+table.key+","+table.value+" FROM "+table.name+" WHERE "+table.key+" > ? ORDER BY "+table.key+" LIMIT ?", afterID, limit+1)
	}
	if err != nil {
		return nil, 0, false, fmt.Errorf("store: read %s page: %w", name, err)
	}
	defer rows.Close()
	out := make([]RawRecord, 0, limit+1)
	for rows.Next() {
		record, err := scanRecord(name, rows)
		if err != nil {
			return nil, 0, false, err
		}
		out = append(out, record)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, false, fmt.Errorf("store: read %s page: %w", name, err)
	}
	hasMore := len(out) > limit
	if hasMore {
		out = out[:limit]
	}
	return out, cursor, hasMore, nil
}

// GetRecord returns one record, or nil Data when it does not exist, together with the change
// cursor the answer belongs to. Device credentials are blanked.
func (s *SQLiteStore) GetRecord(ctx context.Context, name, id string) (RawRecord, uint64, error) {
	table, err := s.recordTable(name)
	if err != nil {
		return RawRecord{}, 0, err
	}
	var cursor uint64
	var data sql.NullString
	query := "SELECT COALESCE((SELECT seq FROM temp.sqlite_sequence WHERE name = ?),0)," +
		"(SELECT " + table.value + " FROM " + table.name + " WHERE " + table.key + " = ?)"
	if err := s.db.QueryRowContext(ctx, query, changeJournalTable, id).Scan(&cursor, &data); err != nil {
		return RawRecord{}, 0, fmt.Errorf("store: read %s record: %w", name, err)
	}
	if !data.Valid {
		return RawRecord{ID: id}, cursor, nil
	}
	record := RawRecord{ID: id, Data: json.RawMessage(data.String)}
	if name == "settings" {
		redacted, err := redactRecordSettings(record.Data)
		if err != nil {
			return RawRecord{}, 0, err
		}
		record.Data = redacted
	}
	return record, cursor, nil
}

// maxGetRecordsBatch stays comfortably below SQLite's bind-parameter limit.
const maxGetRecordsBatch = 500

// GetRecords returns the requested records that exist in a table, together with the change cursor
// they belong to, all read in one transaction. Device credentials are blanked.
func (s *SQLiteStore) GetRecords(ctx context.Context, name string, ids []string) ([]RawRecord, uint64, error) {
	table, err := s.recordTable(name)
	if err != nil {
		return nil, 0, err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, 0, fmt.Errorf("store: begin reading %s: %w", name, err)
	}
	defer func() { _ = tx.Rollback() }()
	cursor, err := changeCursor(tx)
	if err != nil {
		return nil, 0, err
	}
	if len(ids) == 0 {
		return nil, cursor, nil
	}
	out := make([]RawRecord, 0, len(ids))
	for start := 0; start < len(ids); start += maxGetRecordsBatch {
		chunk := ids[start:min(start+maxGetRecordsBatch, len(ids))]
		marks := strings.Repeat("?,", len(chunk)-1) + "?"
		args := make([]any, len(chunk))
		for i, id := range chunk {
			args[i] = id
		}
		rows, err := tx.QueryContext(ctx, "SELECT "+table.key+","+table.value+" FROM "+table.name+" WHERE "+table.key+" IN ("+marks+")", args...)
		if err != nil {
			return nil, 0, fmt.Errorf("store: read %s records: %w", name, err)
		}
		for rows.Next() {
			record, err := scanRecord(name, rows)
			if err != nil {
				_ = rows.Close()
				return nil, 0, err
			}
			out = append(out, record)
		}
		if err := rows.Err(); err != nil {
			_ = rows.Close()
			return nil, 0, fmt.Errorf("store: read %s records: %w", name, err)
		}
		_ = rows.Close()
	}
	return out, cursor, nil
}

// CommitAt applies changes in one transaction, only while the change cursor still equals base,
// and returns the cursor after the write. If anything else was written since base it returns
// ErrStaleCommit and writes nothing.
func (s *SQLiteStore) CommitAt(ctx context.Context, base uint64, changes []RecordChange) (uint64, error) {
	return s.commitAt(ctx, changes, replayOptions{expected: true, atCursor: true, base: base})
}

// TurnAt is CommitAt for changes that make this household the same as another copy of it, or another
// household: what that one says about the decimals of a currency holds.
func (s *SQLiteStore) TurnAt(ctx context.Context, base uint64, changes []RecordChange) (uint64, error) {
	return s.commitAt(ctx, changes, replayOptions{expected: true, atCursor: true, base: base, whole: true})
}

func (s *SQLiteStore) commitAt(ctx context.Context, changes []RecordChange, options replayOptions) (uint64, error) {
	base := options.base
	if len(changes) == 0 {
		return base, nil
	}
	through, err := s.commitChanges(ctx, changes, options)
	if err == nil {
		s.commitsMu.Lock()
		s.commits = append(s.commits, commitRange{after: base, through: through})
		s.commitsMu.Unlock()
	}
	return through, err
}

func (s *SQLiteStore) recordTable(name string) (recordTable, error) {
	if err := s.ensureDebtPaymentSchema(); err != nil {
		return recordTable{}, err
	}
	if table, ok := recordTableByName()[name]; ok {
		return table, nil
	}
	return recordTable{}, fmt.Errorf("store: unknown table %q", name)
}

type rowQuerier interface {
	QueryRow(query string, args ...any) *sql.Row
}

func changeCursor(q rowQuerier) (uint64, error) {
	var cursor uint64
	err := q.QueryRow("SELECT COALESCE((SELECT seq FROM temp.sqlite_sequence WHERE name = ?),0)", changeJournalTable).Scan(&cursor)
	if err != nil {
		return 0, fmt.Errorf("store: read change cursor: %w", err)
	}
	return cursor, nil
}

func scanRecord(table string, row interface{ Scan(...any) error }) (RawRecord, error) {
	var id, data string
	if err := row.Scan(&id, &data); err != nil {
		return RawRecord{}, fmt.Errorf("store: read %s record: %w", table, err)
	}
	record := RawRecord{ID: id, Data: json.RawMessage(data)}
	if table == "settings" {
		redacted, err := redactRecordSettings(record.Data)
		if err != nil {
			return RawRecord{}, err
		}
		record.Data = redacted
	}
	return record, nil
}

// RecordTables returns the names of the tables that hold records and named values.
func RecordTables() []string {
	tables := allRecordTables()
	names := make([]string, len(tables))
	for i, table := range tables {
		names[i] = table.name
	}
	return names
}
