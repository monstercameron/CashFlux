// SPDX-License-Identifier: MIT

package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"

	"github.com/ncruces/go-sqlite3"
	"github.com/ncruces/go-sqlite3/driver"
)

// pageStatement reads the pages of a table after the first one. A long table is read in many small pages,
// and SQLite takes longer to work out a question than to answer it, so the question is kept until the last
// page. Whoever holds the connection may use it, see SQLiteStore.reading.
type pageStatement struct {
	conn  *sqlite3.Conn // the statement belongs to a connection
	query string
	*sqlite3.Stmt
}

// close forgets the statement. The connection cannot be closed before.
func (p *pageStatement) close() error {
	if p.Stmt == nil {
		return nil
	}
	err := p.Stmt.Close()
	*p = pageStatement{}
	return err
}

// pageQuery asks for the records of a table after ?, or the first ones. SQLite works a question out
// a second time when its limit is a parameter, so the limit is a number in the text.
func pageQuery(table recordTable, first bool, limit int) string {
	after := " WHERE " + table.key + ">?"
	if first {
		after = ""
	}
	return "SELECT " + table.key + "," + table.value + " FROM " + table.name + after + " ORDER BY " + table.key + " LIMIT " + strconv.Itoa(limit)
}

// scanDirect steps through one SQLite query on conn and passes each row's raw JSON slice directly
// to visit without cloning it. The slice is valid only during the visit call.
func scanDirect(ctx context.Context, conn *sql.Conn, table recordTable, query string, visit func(id string, data []byte) error) error {
	err := conn.Raw(func(held any) (err error) {
		c, ok := held.(driver.Conn)
		if !ok {
			return errors.New("not a connection of the SQLite driver")
		}
		stmt, _, err := c.Raw().Prepare(query)
		if err != nil {
			return err
		}
		defer func() { err = errors.Join(err, stmt.Close()) }()
		for stmt.Step() {
			if err := visitRecord(table.name, stmt.ColumnText(0), stmt.ColumnRawText(1), visit); err != nil {
				return err
			}
		}
		return errors.Join(stmt.Err(), ctx.Err())
	})
	if err != nil {
		return fmt.Errorf("store: read %s: %w", table.name, err)
	}
	return nil
}

// scanPage visits up to limit records of table (all after afterID when non-empty) without cloning
// each row's JSON bytes. It keeps the prepared statement on s.page across continuation pages.
func (s *SQLiteStore) scanPage(ctx context.Context, conn *sql.Conn, table recordTable, afterID string, limit int, visit func(id string, data []byte) error) (lastID string, more bool, err error) {
	fetch := limit + 1
	if afterID == "" {
		count := 0
		err = scanDirect(ctx, conn, table, pageQuery(table, true, fetch), func(id string, data []byte) error {
			if count == limit {
				more = true
				return nil
			}
			count++
			lastID = id
			return visit(id, data)
		})
		return lastID, more, err
	}
	err = conn.Raw(func(held any) (err error) {
		c, ok := held.(driver.Conn)
		if !ok {
			return errors.New("not a connection of the SQLite driver")
		}
		raw, query, page := c.Raw(), pageQuery(table, false, fetch), &s.page
		if page.conn != raw || page.query != query {
			if err := page.close(); err != nil {
				return err
			}
			stmt, _, err := raw.Prepare(query)
			if err != nil {
				return err
			}
			*page = pageStatement{raw, query, stmt}
		}
		defer func() {
			if wrong := page.Reset(); err == nil { // it repeats what went wrong
				err = wrong
			}
			if !more || err != nil {
				err = errors.Join(err, page.close())
			}
		}()
		if err := page.BindText(1, afterID); err != nil {
			return err
		}
		count := 0
		for page.Step() {
			if count == limit {
				more = true
				break
			}
			id := page.ColumnText(0)
			if err := visitRecord(table.name, id, page.ColumnRawText(1), visit); err != nil {
				return err
			}
			count++
			lastID = id
		}
		return errors.Join(page.Err(), ctx.Err())
	})
	if err != nil {
		return "", false, fmt.Errorf("store: read %s: %w", table.name, err)
	}
	return lastID, more, nil
}

func visitRecord(table, id string, data []byte, visit func(id string, data []byte) error) error {
	if table == "settings" {
		redacted, err := redactRecordSettings(json.RawMessage(data))
		if err != nil {
			return err
		}
		return visit(id, redacted)
	}
	return visit(id, data)
}

// forgetPage closes the statement of a reader that stopped before the last page.
func (s *SQLiteStore) forgetPage() error {
	conn, err := s.db.Conn(context.Background())
	if err != nil {
		return nil // it is closed already, and nothing was left open then
	}
	defer func() { _ = conn.Close() }()
	return conn.Raw(func(any) error { return s.page.close() })
}

// rawRecord is a record as it leaves the store: without the credentials of the device.
func rawRecord(table, id string, data json.RawMessage) (RawRecord, error) {
	record := RawRecord{ID: id, Data: data}
	if table == "settings" {
		redacted, err := redactRecordSettings(record.Data)
		if err != nil {
			return RawRecord{}, err
		}
		record.Data = redacted
	}
	return record, nil
}
