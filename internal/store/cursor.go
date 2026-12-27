// SPDX-License-Identifier: MIT

package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/ncruces/go-sqlite3"
	"github.com/ncruces/go-sqlite3/driver"

	"github.com/monstercameron/CashFlux/internal/domain"
)

// knownCursor is the change cursor together with what tells whether it still holds.
//
// The cursor is the number of the last row in the change journal, and only an INSERT moves it. SQLite
// counts the rows that statements on a connection insert, change and delete, and never lowers that
// count, not when a transaction is rolled back either. So while the count is the same and no
// transaction is open, the cursor is the same. Reading the count takes no SQL.
type knownCursor struct {
	conn    *sqlite3.Conn // the count belongs to a connection
	changes int64
	at      uint64
	// members are the ones read at this cursor, or nil. See ListMembers.
	members *[]domain.Member
}

// reading runs read on the store's only connection, together with the change cursor that everything
// read there belongs to. Nobody can write until it returns, so it needs no transaction.
func (s *SQLiteStore) reading(ctx context.Context, read func(conn *sql.Conn, cursor uint64) error) error {
	conn, err := s.db.Conn(ctx)
	if err != nil {
		return fmt.Errorf("store: wait for the database: %w", err)
	}
	defer func() { _ = conn.Close() }()
	cursor, err := s.cursorOn(ctx, conn)
	if err != nil {
		return err
	}
	return read(conn, cursor)
}

// cursorOn returns the change cursor. The caller holds the connection and has no transaction open, and
// that is also what guards s.known.
func (s *SQLiteStore) cursorOn(ctx context.Context, conn *sql.Conn) (uint64, error) {
	var now knownCursor
	err := conn.Raw(func(held any) error {
		c, ok := held.(driver.Conn)
		if !ok {
			return errors.New("not a connection of the SQLite driver")
		}
		now.conn, now.changes = c.Raw(), c.Raw().TotalChanges()
		return nil
	})
	if err != nil {
		return 0, fmt.Errorf("store: count changes: %w", err)
	}
	if known := s.known; known.conn == now.conn && known.changes == now.changes {
		return known.at, nil
	}
	if now.at, err = changeCursor(ctx, conn); err != nil {
		return 0, err
	}
	s.known = now
	return now.at, nil
}
