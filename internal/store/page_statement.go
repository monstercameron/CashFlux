// SPDX-License-Identifier: MIT

package store

import (
	"bytes"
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

// nextPage appends the records after an id to out.
func (s *SQLiteStore) nextPage(ctx context.Context, conn *sql.Conn, table recordTable, afterID string, limit int, out []RawRecord) ([]RawRecord, error) {
	err := conn.Raw(func(held any) (err error) {
		c, ok := held.(driver.Conn)
		if !ok {
			return errors.New("not a connection of the SQLite driver")
		}
		raw, query, page := c.Raw(), pageQuery(table, false, limit), &s.page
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
			if len(out) < limit || err != nil {
				err = errors.Join(err, page.close())
			}
		}()
		if err := page.BindText(1, afterID); err != nil {
			return err
		}
		for page.Step() {
			record, err := rawRecord(table.name, page.ColumnText(0), bytes.Clone(page.ColumnRawText(1)))
			if err != nil {
				return err
			}
			out = append(out, record)
		}
		return errors.Join(page.Err(), ctx.Err())
	})
	if err != nil {
		return nil, fmt.Errorf("store: read %s: %w", table.name, err)
	}
	return out, nil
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
