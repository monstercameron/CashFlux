// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package server

import (
	"context"
	"database/sql"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"time"

	_ "github.com/ncruces/go-sqlite3/driver" // registers the pure-Go sqlite3 driver
)

const CurrentServerSchemaVersion = 27
const sqliteBusyTimeoutMillis = 5000

// Store owns the backend SQLite database.
type Store struct {
	db      *sql.DB
	metrics *Metrics
}

// OpenStore opens or creates the server database at path and applies migrations.
func OpenStore(path string) (*Store, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, fmt.Errorf("server store: mkdir: %w", err)
	}
	db, err := sql.Open("sqlite3", path)
	if err != nil {
		return nil, fmt.Errorf("server store: open: %w", err)
	}
	db.SetMaxOpenConns(1)
	db.SetMaxIdleConns(1)
	if _, err := db.Exec(fmt.Sprintf("PRAGMA foreign_keys = ON; PRAGMA journal_mode = WAL; PRAGMA secure_delete = ON; PRAGMA busy_timeout = %d;", sqliteBusyTimeoutMillis)); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("server store: pragmas: %w", err)
	}
	s := &Store{db: db}
	if err := s.migrate(); err != nil {
		_ = db.Close()
		return nil, err
	}
	if err := s.forgetReadableReplays(); err != nil {
		_ = db.Close()
		return nil, err
	}
	return s, nil
}

// DryRunStoreMigrations applies migrations to a temporary copy of path and
// returns the migrated schema version without mutating the live database.
func DryRunStoreMigrations(path string) (int, error) {
	tempDir, err := os.MkdirTemp("", "cashflux-migrate-check-*")
	if err != nil {
		return 0, fmt.Errorf("server store: migration dry-run tempdir: %w", err)
	}
	defer func() { _ = os.RemoveAll(tempDir) }()
	tempPath := filepath.Join(tempDir, filepath.Base(path))
	if _, err := os.Stat(path); err == nil {
		if err := copyStoreFile(path, tempPath); err != nil {
			return 0, err
		}
		for _, suffix := range []string{"-wal", "-shm"} {
			if _, err := os.Stat(path + suffix); err == nil {
				if err := copyStoreFile(path+suffix, tempPath+suffix); err != nil {
					return 0, err
				}
			} else if err != nil && !os.IsNotExist(err) {
				return 0, fmt.Errorf("server store: migration dry-run stat sidecar: %w", err)
			}
		}
	} else if err != nil && !os.IsNotExist(err) {
		return 0, fmt.Errorf("server store: migration dry-run stat: %w", err)
	}
	store, err := OpenStore(tempPath)
	if err != nil {
		return 0, fmt.Errorf("server store: migration dry-run: %w", err)
	}
	defer func() { _ = store.Close() }()
	version, err := store.SchemaVersion()
	if err != nil {
		return 0, fmt.Errorf("server store: migration dry-run version: %w", err)
	}
	return version, nil
}

func copyStoreFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return fmt.Errorf("server store: migration dry-run open %s: %w", filepath.Base(src), err)
	}
	defer func() { _ = in.Close() }()
	if err := os.MkdirAll(filepath.Dir(dst), 0o700); err != nil {
		return fmt.Errorf("server store: migration dry-run mkdir: %w", err)
	}
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return fmt.Errorf("server store: migration dry-run create %s: %w", filepath.Base(dst), err)
	}
	_, copyErr := io.Copy(out, in)
	closeErr := out.Close()
	if copyErr != nil {
		return fmt.Errorf("server store: migration dry-run copy %s: %w", filepath.Base(src), copyErr)
	}
	if closeErr != nil {
		return fmt.Errorf("server store: migration dry-run close %s: %w", filepath.Base(dst), closeErr)
	}
	return nil
}

// Close releases the database.
func (s *Store) Close() error { return s.db.Close() }

func (s *Store) SetMetrics(metrics *Metrics) {
	if s != nil {
		s.metrics = metrics
	}
}

func (s *Store) observeDB(operation string, start time.Time) {
	if s != nil {
		s.metrics.ObserveDB(operation, time.Since(start))
	}
}

// CheckpointWAL flushes the SQLite write-ahead log back into the main database file.
func (s *Store) CheckpointWAL(ctx context.Context) error {
	if s == nil || s.db == nil {
		return fmt.Errorf("server store: not configured")
	}
	defer s.observeDB("CheckpointWAL", time.Now())
	if _, err := s.db.ExecContext(ctx, "PRAGMA wal_checkpoint(TRUNCATE);"); err != nil {
		return fmt.Errorf("server store: checkpoint wal: %w", err)
	}
	return nil
}

// Ready verifies the backing store can serve requests.
func (s *Store) Ready() error {
	if s == nil || s.db == nil {
		return fmt.Errorf("server store: not configured")
	}
	defer s.observeDB("Ready", time.Now())
	if err := s.db.Ping(); err != nil {
		return fmt.Errorf("server store: ping: %w", err)
	}
	if _, err := s.SchemaVersion(); err != nil {
		return err
	}
	return nil
}

// SchemaVersion returns the current migrated server schema version.
func (s *Store) SchemaVersion() (int, error) {
	defer s.observeDB("SchemaVersion", time.Now())
	var v int
	err := s.db.QueryRow("SELECT version FROM schema_meta WHERE id = 1").Scan(&v)
	if err != nil {
		return 0, fmt.Errorf("server store: schema version: %w", err)
	}
	return v, nil
}

func (s *Store) migrate() error {
	if _, err := s.db.Exec(`CREATE TABLE IF NOT EXISTS schema_meta (id INTEGER PRIMARY KEY CHECK (id = 1), version INTEGER NOT NULL);`); err != nil {
		return fmt.Errorf("server store: schema meta: %w", err)
	}
	var version int
	err := s.db.QueryRow("SELECT version FROM schema_meta WHERE id = 1").Scan(&version)
	if err == sql.ErrNoRows {
		version = 0
	} else if err != nil {
		return fmt.Errorf("server store: read schema version: %w", err)
	}
	if version > CurrentServerSchemaVersion {
		return fmt.Errorf("server store: schema version %d is newer than supported version %d", version, CurrentServerSchemaVersion)
	}
	if version < 1 {
		if err := s.migrateTo1(); err != nil {
			return err
		}
		version = 1
	}
	if version < 2 {
		if err := s.migrateTo2(); err != nil {
			return err
		}
		version = 2
	}
	if version < 3 {
		if err := s.migrateTo3(); err != nil {
			return err
		}
		version = 3
	}
	if version < 4 {
		if err := s.migrateTo4(); err != nil {
			return err
		}
		version = 4
	}
	if version < 5 {
		if err := s.migrateTo5(); err != nil {
			return err
		}
		version = 5
	}
	if version < 6 {
		if err := s.migrateTo6(); err != nil {
			return err
		}
		version = 6
	}
	if version < 7 {
		if err := s.migrateTo7(); err != nil {
			return err
		}
		version = 7
	}
	if version < 8 {
		if err := s.migrateTo8(); err != nil {
			return err
		}
		version = 8
	}
	if version < 9 {
		if err := s.migrateTo9(); err != nil {
			return err
		}
		version = 9
	}
	if version < 10 {
		if err := s.migrateTo10(); err != nil {
			return err
		}
		version = 10
	}
	if version < 11 {
		if err := s.migrateTo11(); err != nil {
			return err
		}
		version = 11
	}
	if version < 12 {
		if err := s.migrateTo12(); err != nil {
			return err
		}
		version = 12
	}
	if version < 13 {
		if err := s.migrateTo13(); err != nil {
			return err
		}
		version = 13
	}
	if version < 14 {
		if err := s.migrateTo14(); err != nil {
			return err
		}
		version = 14
	}
	if version < 15 {
		if err := s.migrateTo15(); err != nil {
			return err
		}
		version = 15
	}
	if version < 16 {
		if err := s.migrateTo16(); err != nil {
			return err
		}
		version = 16
	}
	if version < 17 {
		if err := s.migrateTo17(); err != nil {
			return err
		}
		version = 17
	}
	if version < 18 {
		if err := s.migrateTo18(); err != nil {
			return err
		}
		version = 18
	}
	if version < 19 {
		if err := s.migrateTo19(); err != nil {
			return err
		}
		version = 19
	}
	if version < 20 {
		if err := s.migrateTo20(); err != nil {
			return err
		}
		version = 20
	}
	if version < 21 {
		if err := s.migrateTo21(); err != nil {
			return err
		}
		version = 21
	}
	if version < 22 {
		if err := s.migrateTo22(); err != nil {
			return err
		}
		version = 22
	}
	if version < 23 {
		if err := s.migrateTo23(); err != nil {
			return err
		}
		version = 23
	}
	if version < 24 {
		if err := s.migrateTo24(); err != nil {
			return err
		}
		version = 24
	}
	if version < 25 {
		if err := s.migrateTo25(); err != nil {
			return err
		}
		version = 25
	}
	if version < 26 {
		if err := s.migrateTo26(); err != nil {
			return err
		}
		version = 26
	}
	if version < 27 {
		if err := s.migrateTo27(); err != nil {
			return err
		}
		version = 27
	}
	if _, err := s.db.Exec(`INSERT INTO schema_meta(id, version) VALUES(1, ?) ON CONFLICT(id) DO UPDATE SET version = excluded.version`, version); err != nil {
		return fmt.Errorf("server store: write schema version: %w", err)
	}
	return nil
}

// migrateTo20 stores the requester binding that consumed each refresh token.
func (s *Store) migrateTo20() error {
	tx, err := s.db.Begin()
	if err != nil {
		return fmt.Errorf("server store: migrate v20 begin: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	rows, err := tx.Query(`SELECT name FROM pragma_table_info('refresh_tokens')`)
	if err != nil {
		return fmt.Errorf("server store: migrate v20 inspect refresh_tokens: %w", err)
	}
	hasBinding := false
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			rows.Close()
			return fmt.Errorf("server store: migrate v20 inspect refresh_tokens: %w", err)
		}
		if name == "rotation_binding" {
			hasBinding = true
		}
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return fmt.Errorf("server store: migrate v20 inspect refresh_tokens: %w", err)
	}
	if err := rows.Close(); err != nil {
		return fmt.Errorf("server store: migrate v20 close refresh_tokens: %w", err)
	}
	if !hasBinding {
		if _, err := tx.Exec(`ALTER TABLE refresh_tokens ADD COLUMN rotation_binding TEXT NOT NULL DEFAULT '';`); err != nil {
			return fmt.Errorf("server store: migrate v20 add rotation binding: %w", err)
		}
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("server store: migrate v20 commit: %w", err)
	}
	return nil
}

func (s *Store) migrateTo19() error {
	tx, err := s.db.Begin()
	if err != nil {
		return fmt.Errorf("server store: migrate v19 begin: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	for _, stmt := range []string{
		`CREATE TABLE IF NOT EXISTS change_log (
  user_id TEXT NOT NULL, workspace_id TEXT NOT NULL, seq INTEGER NOT NULL,
  change_id TEXT NOT NULL, device_id TEXT NOT NULL, size INTEGER NOT NULL,
  created_at TEXT NOT NULL, blob BLOB NOT NULL,
  PRIMARY KEY(user_id, workspace_id, seq), UNIQUE(user_id, workspace_id, change_id)
)`,
		`CREATE TABLE IF NOT EXISTS ws_head (
  user_id TEXT NOT NULL, workspace_id TEXT NOT NULL, next_seq INTEGER NOT NULL,
  deleted_at TEXT NOT NULL DEFAULT '', PRIMARY KEY(user_id, workspace_id)
)`,
		`CREATE TABLE IF NOT EXISTS ws_snapshot (
  user_id TEXT NOT NULL, workspace_id TEXT NOT NULL, covers_seq INTEGER NOT NULL,
  created_at TEXT NOT NULL, blob BLOB NOT NULL,
  PRIMARY KEY(user_id, workspace_id, covers_seq)
)`,
		`CREATE TABLE IF NOT EXISTS keyring (
  user_id TEXT NOT NULL, workspace_id TEXT NOT NULL, version INTEGER NOT NULL,
  blob BLOB NOT NULL, PRIMARY KEY(user_id, workspace_id)
)`,
		`CREATE TABLE IF NOT EXISTS pairing_relay (
	  user_id TEXT NOT NULL, id TEXT NOT NULL, created_at TEXT NOT NULL,
	  expires_at TEXT NOT NULL, blob BLOB NOT NULL, PRIMARY KEY(user_id,id)
)`,
		`CREATE INDEX IF NOT EXISTS pairing_relay_expiry ON pairing_relay(expires_at)`,
		`CREATE TABLE IF NOT EXISTS server_meta (name TEXT PRIMARY KEY, value TEXT NOT NULL)`,
	} {
		if _, err := tx.Exec(stmt); err != nil {
			return fmt.Errorf("server store: migrate v19 schema: %w", err)
		}
	}
	if _, err := tx.Exec(`WITH random_id(value) AS (SELECT lower(hex(randomblob(16)))) INSERT OR IGNORE INTO server_meta(name,value) SELECT 'server_id',substr(value,1,8)||'-'||substr(value,9,4)||'-4'||substr(value,14,3)||'-'||substr('89ab',abs(random())%4+1,1)||substr(value,18,3)||'-'||substr(value,21,12) FROM random_id`); err != nil {
		return fmt.Errorf("server store: migrate v19 server id: %w", err)
	}
	if _, err := tx.Exec(`INSERT INTO schema_meta(id, version) VALUES(1, 19) ON CONFLICT(id) DO UPDATE SET version = 19`); err != nil {
		return fmt.Errorf("server store: migrate v19 version: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("server store: migrate v19 commit: %w", err)
	}
	return nil
}

func (s *Store) migrateTo1() error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.Exec(serverSchemaV1); err != nil {
		return fmt.Errorf("server store: migrate v1: %w", err)
	}
	return tx.Commit()
}

func (s *Store) migrateTo2() error {
	if _, err := s.db.Exec(serverSchemaV2); err != nil {
		return fmt.Errorf("server store: migrate v2: %w", err)
	}
	return nil
}

func (s *Store) migrateTo3() error {
	if _, err := s.db.Exec(serverSchemaV3); err != nil {
		return fmt.Errorf("server store: migrate v3: %w", err)
	}
	return nil
}

func (s *Store) migrateTo4() error {
	if _, err := s.db.Exec(serverSchemaV4); err != nil {
		return fmt.Errorf("server store: migrate v4: %w", err)
	}
	return nil
}

func (s *Store) migrateTo5() error {
	if _, err := s.db.Exec(serverSchemaV5); err != nil {
		return fmt.Errorf("server store: migrate v5: %w", err)
	}
	return nil
}

func (s *Store) migrateTo6() error {
	if _, err := s.db.Exec(serverSchemaV6); err != nil {
		return fmt.Errorf("server store: migrate v6: %w", err)
	}
	return nil
}

func (s *Store) migrateTo7() error {
	// ALTER TABLE ADD COLUMN is not idempotent, and a re-run migration (e.g. after a
	// forced version reset) must not fail on an already-present column. Guard on the
	// column's existence via table_info.
	has, err := s.columnExists("users", "suspended_at")
	if err != nil {
		return fmt.Errorf("server store: migrate v7: %w", err)
	}
	if has {
		return nil
	}
	if _, err := s.db.Exec(serverSchemaV7); err != nil {
		return fmt.Errorf("server store: migrate v7: %w", err)
	}
	return nil
}

// migrateTo8 backs the Custom Sync identity core (TODOS.md C418-C422): a
// device_label on each refresh-token family so the device/session list has a
// human-readable name, and phone_number/password_hash on users so SMS and
// username/password enrollment extend the SAME users table rather than a
// parallel identity table (matching the existing "provider:subject" id
// convention — see internal/server/repository.go User). Every ALTER is
// guarded by columnExists because ALTER TABLE ADD COLUMN is not idempotent
// and a re-run migration must not fail on an already-present column.
func (s *Store) migrateTo8() error {
	if has, err := s.columnExists("refresh_tokens", "device_label"); err != nil {
		return fmt.Errorf("server store: migrate v8: %w", err)
	} else if !has {
		if _, err := s.db.Exec(`ALTER TABLE refresh_tokens ADD COLUMN device_label TEXT NOT NULL DEFAULT '';`); err != nil {
			return fmt.Errorf("server store: migrate v8: %w", err)
		}
	}
	if has, err := s.columnExists("users", "phone_number"); err != nil {
		return fmt.Errorf("server store: migrate v8: %w", err)
	} else if !has {
		if _, err := s.db.Exec(`ALTER TABLE users ADD COLUMN phone_number TEXT NOT NULL DEFAULT '';`); err != nil {
			return fmt.Errorf("server store: migrate v8: %w", err)
		}
	}
	if has, err := s.columnExists("users", "password_hash"); err != nil {
		return fmt.Errorf("server store: migrate v8: %w", err)
	} else if !has {
		if _, err := s.db.Exec(`ALTER TABLE users ADD COLUMN password_hash TEXT NOT NULL DEFAULT '';`); err != nil {
			return fmt.Errorf("server store: migrate v8: %w", err)
		}
	}
	// A partial unique index (rather than a column-level UNIQUE, which SQLite's
	// ALTER TABLE ADD COLUMN cannot express) so any number of users with no
	// phone number yet ('') coexist, while two users can never claim the same
	// verified phone number.
	if _, err := s.db.Exec(`CREATE UNIQUE INDEX IF NOT EXISTS idx_users_phone_number ON users(phone_number) WHERE phone_number != '';`); err != nil {
		return fmt.Errorf("server store: migrate v8: %w", err)
	}
	return nil
}

// migrateTo9 adds subscriptions.last_event_at (TODOS.md C430): the
// provider-supplied event timestamp of the most recent webhook that mutated
// this subscription's status. Webhook delivery is at-least-once but not
// ordered — a delayed "past_due" retry can otherwise arrive after a newer
// "canceled" event and silently un-cancel the row. Guarding every
// status-affecting apply with "only write if this event is newer than what's
// already there" needs a durable per-subscription high-water mark, hence the
// column (in-memory tracking would not survive a restart or a multi-instance
// deployment).
func (s *Store) migrateTo9() error {
	if has, err := s.columnExists("subscriptions", "last_event_at"); err != nil {
		return fmt.Errorf("server store: migrate v9: %w", err)
	} else if !has {
		if _, err := s.db.Exec(`ALTER TABLE subscriptions ADD COLUMN last_event_at TEXT NOT NULL DEFAULT '';`); err != nil {
			return fmt.Errorf("server store: migrate v9: %w", err)
		}
	}
	return nil
}

// migrateTo10 adds the pairing_codes table backing AuthService.RedeemPairingCode
// (TODOS.md C421): a short-lived, single-use code the portal mints for an
// existing account so a new device can link to it without re-entering a
// password. A dedicated table (rather than reusing refresh_tokens/users) keeps
// the code's short TTL and single-use consumption independent of session
// lifecycle, and lets an unconsumed, expired code simply age out.
//
// It also adds users.recovery_code_hash (TODOS.md C422): a bcrypt hash of the
// one-time account-recovery code shown to a Register caller exactly once.
// Password accounts have no email/SMS-backed recovery path, so this is the
// only thing standing between a forgotten password and a locked-out account;
// storing only the hash (never the plaintext) means a later ResetPassword
// ticket can verify a presented recovery code without this column itself
// being a second password.
func (s *Store) migrateTo10() error {
	if _, err := s.db.Exec(`
CREATE TABLE IF NOT EXISTS pairing_codes (
	code TEXT PRIMARY KEY,
	user_id TEXT NOT NULL,
	created_at TEXT NOT NULL,
	expires_at TEXT NOT NULL,
	consumed_at TEXT NOT NULL DEFAULT ''
);
CREATE INDEX IF NOT EXISTS idx_pairing_codes_user_id ON pairing_codes(user_id);
`); err != nil {
		return fmt.Errorf("server store: migrate v10: %w", err)
	}
	if has, err := s.columnExists("users", "recovery_code_hash"); err != nil {
		return fmt.Errorf("server store: migrate v10: %w", err)
	} else if !has {
		if _, err := s.db.Exec(`ALTER TABLE users ADD COLUMN recovery_code_hash TEXT NOT NULL DEFAULT '';`); err != nil {
			return fmt.Errorf("server store: migrate v10: %w", err)
		}
	}
	return nil
}

// migrateTo11 originally added the setup_codes table backing a phone/SMS
// enrollment gate (Config.SetupCode) and users.phone_verified_at. Both are now
// vestigial: phone/SMS sign-in was removed entirely (replaced by an
// admin-approved device-pairing bootstrap), so nothing reads or writes either
// anymore. Left in place rather than migrated away — a SQLite column/table
// drop isn't worth the risk for schema nothing references.
func (s *Store) migrateTo11() error {
	if _, err := s.db.Exec(`
CREATE TABLE IF NOT EXISTS setup_codes (
	code_hash TEXT PRIMARY KEY,
	consumed_at TEXT NOT NULL DEFAULT ''
);
`); err != nil {
		return fmt.Errorf("server store: migrate v11: %w", err)
	}
	if has, err := s.columnExists("users", "phone_verified_at"); err != nil {
		return fmt.Errorf("server store: migrate v11: %w", err)
	} else if !has {
		if _, err := s.db.Exec(`ALTER TABLE users ADD COLUMN phone_verified_at TEXT NOT NULL DEFAULT '';`); err != nil {
			return fmt.Errorf("server store: migrate v11: %w", err)
		}
	}
	return nil
}

// migrateTo12 originally added the invite_codes table backing admin-mintable
// single-use phone-enrollment invites — a companion to the now-removed
// setup_codes gate. Vestigial along with it (see migrateTo11's doc comment):
// nothing mints, reads, or consumes rows here anymore. Left in place rather
// than migrated away.
func (s *Store) migrateTo12() error {
	if _, err := s.db.Exec(`
CREATE TABLE IF NOT EXISTS invite_codes (
	code TEXT PRIMARY KEY,
	created_at TEXT NOT NULL,
	expires_at TEXT NOT NULL,
	consumed_at TEXT NOT NULL DEFAULT ''
);
`); err != nil {
		return fmt.Errorf("server store: migrate v12: %w", err)
	}
	return nil
}

// migrateTo13 adds the pending_devices table backing the admin-approved
// device-pairing bootstrap (TODOS.md C454): an unauthenticated device asks to
// be paired, an admin approves or rejects it from the portfolio console, and
// on approval a pairing code is minted and attached to the row so
// WatchPairingStatus can push it to the waiting device. A dedicated table
// (rather than reusing pairing_codes) keeps the request's own lifecycle
// (pending/approved/rejected, tied to a device-chosen label) independent of
// the code itself, which pairing_codes already models for a DIFFERENT
// purpose (an existing account minting a code for a device it already
// trusts) — this table is earlier in the trust chain, before any account is
// involved at all.
//
// It also adds users.username (TEXT, partial-unique like phone_number):
// SetPassword needs to attach a login username/password to whatever account
// the caller's session already belongs to (which may have originated from
// token-mode, OAuth, or pairing — not necessarily the `local:` id scheme
// CreateLocalUser's Register path uses), so login lookup must key off a
// column decoupled from the row's id, not a deterministic id derived from
// the username. GetLocalUserByUsername switches to this column; existing
// `local:`-id rows backfill it from `subject` (Register already set
// subject = username for those), so Login for accounts created before this
// migration keeps working unchanged.
func (s *Store) migrateTo13() error {
	if _, err := s.db.Exec(`
CREATE TABLE IF NOT EXISTS pending_devices (
	device_id TEXT PRIMARY KEY,
	label TEXT NOT NULL,
	status TEXT NOT NULL,
	pairing_code TEXT NOT NULL DEFAULT '',
	requested_at TEXT NOT NULL,
	expires_at TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_pending_devices_status ON pending_devices(status);
`); err != nil {
		return fmt.Errorf("server store: migrate v13: %w", err)
	}
	if has, err := s.columnExists("users", "username"); err != nil {
		return fmt.Errorf("server store: migrate v13: %w", err)
	} else if !has {
		if _, err := s.db.Exec(`ALTER TABLE users ADD COLUMN username TEXT NOT NULL DEFAULT '';`); err != nil {
			return fmt.Errorf("server store: migrate v13: %w", err)
		}
	}
	if _, err := s.db.Exec(`UPDATE users SET username = subject WHERE provider = 'local' AND username = '';`); err != nil {
		return fmt.Errorf("server store: migrate v13: backfill username: %w", err)
	}
	if _, err := s.db.Exec(`CREATE UNIQUE INDEX IF NOT EXISTS idx_users_username ON users(username) WHERE username != '';`); err != nil {
		return fmt.Errorf("server store: migrate v13: %w", err)
	}
	return nil
}

// migrateTo14 adds per-account roles. Until now every account this server admitted
// was equal: a device activated for a guest could rewrite the owner's entire
// dataset, because authorization was purely "is this row yours" with no notion of
// what you are allowed to DO with it.
//
// The default is deliberately 'member', not 'owner' and not 'viewer'. 'owner'
// would silently promote every existing account; 'viewer' would revoke write
// access from accounts that legitimately have it — including, on a live
// deployment, the operator's own. 'member' preserves exactly the access every
// pre-migration account already had, so the migration changes no behaviour on its
// own; roles only start mattering once one is explicitly assigned.
//
// The owner account is then promoted explicitly by id, since it is the one account
// whose identity is a known constant (pkg/embed.OwnerAccountID).
func (s *Store) migrateTo14() error {
	if has, err := s.columnExists("users", "role"); err != nil {
		return fmt.Errorf("server store: migrate v14: %w", err)
	} else if !has {
		if _, err := s.db.Exec(`ALTER TABLE users ADD COLUMN role TEXT NOT NULL DEFAULT 'member';`); err != nil {
			return fmt.Errorf("server store: migrate v14: %w", err)
		}
	}
	// Idempotent: re-running promotes the same single row to the same value.
	if _, err := s.db.Exec(`UPDATE users SET role = 'owner' WHERE id = 'device:owner';`); err != nil {
		return fmt.Errorf("server store: migrate v14: promote owner: %w", err)
	}
	// Any row that predates the column and somehow landed blank is a member, not a
	// locked-out account.
	if _, err := s.db.Exec(`UPDATE users SET role = 'member' WHERE role = '' OR role IS NULL;`); err != nil {
		return fmt.Errorf("server store: migrate v14: backfill role: %w", err)
	}
	return nil
}

// migrateTo15 gives a device request a life story instead of a single verdict
// (TODOS.md C700).
//
// Until now a pending_devices row recorded only pending/approved/rejected, and
// nothing at all about what the approval PRODUCED. So an operator looking at a
// device that had already been approved and redeemed saw an empty pending list
// and a device account they could not connect to any request — which is exactly
// the state that made the cam@/mr.e.cameron@ mix-up unreadable from the console.
//
// Four columns close that gap:
//
//   - user_id: the account this request was approved onto. Without it there is
//     no link at all from a device to its account — approval minted a user and
//     forgot which request it came from.
//   - resolved_at / resolved_by: when the request left "pending" and who moved
//     it. The admin and the device itself share one code path today, so a
//     rejected row cannot say whether an operator refused it or the user
//     cancelled from their own browser. Those are different facts.
//   - redeemed_at: whether the approved pairing code was ever actually used. An
//     approval nobody redeemed and an approval in daily use look identical
//     without it.
func (s *Store) migrateTo15() error {
	for _, col := range []struct{ name, ddl string }{
		{"user_id", `ALTER TABLE pending_devices ADD COLUMN user_id TEXT NOT NULL DEFAULT '';`},
		{"resolved_at", `ALTER TABLE pending_devices ADD COLUMN resolved_at TEXT NOT NULL DEFAULT '';`},
		{"resolved_by", `ALTER TABLE pending_devices ADD COLUMN resolved_by TEXT NOT NULL DEFAULT '';`},
		{"redeemed_at", `ALTER TABLE pending_devices ADD COLUMN redeemed_at TEXT NOT NULL DEFAULT '';`},
	} {
		has, err := s.columnExists("pending_devices", col.name)
		if err != nil {
			return fmt.Errorf("server store: migrate v15: %w", err)
		}
		if has {
			continue
		}
		if _, err := s.db.Exec(col.ddl); err != nil {
			return fmt.Errorf("server store: migrate v15: add %s: %w", col.name, err)
		}
	}
	// Finding a device by the account it was approved onto is the console's
	// central question ("which browser is signed in as this user?").
	if _, err := s.db.Exec(`CREATE INDEX IF NOT EXISTS idx_pending_devices_user ON pending_devices(user_id);`); err != nil {
		return fmt.Errorf("server store: migrate v15: index: %w", err)
	}
	// Existing resolved rows get an honest, non-fabricated history: they were
	// resolved at some unrecorded moment by an unrecorded actor. Backfilling
	// resolved_at with "now" would date every historical decision to the
	// deployment of this migration, which is worse than admitting it is unknown.
	if _, err := s.db.Exec(`UPDATE pending_devices SET resolved_by = 'unknown'
WHERE resolved_by = '' AND status <> 'pending';`); err != nil {
		return fmt.Errorf("server store: migrate v15: backfill resolver: %w", err)
	}
	return nil
}

// migrateTo16 adds the two tables that stop a credential outliving the thing it
// authenticates.
//
// deleted_accounts is a tombstone. At the time access tokens were stateless JWTs
// with a 15-minute life and no revocation check (openSignIn looks now), so a
// browser that was signed in when an account was deleted kept pushing afterwards — and ensureUserRow, whose job
// is to materialize a users row on demand, obligingly recreated the account it
// had just been deleted. The row came back with role 'member' and, because
// suspended_at lives on that same row, NOT suspended. So "delete this account"
// silently did not, "erase my data" restored the snapshot on the next sync, and
// a suspended user could self-delete their way back to an active account.
//
// server_secrets holds the session-signing key when the operator has not set
// one. It exists because the previous fallback chain ended at cfg.Token — the
// static bearer token every syncing client holds — which meant anyone with the
// sync token could mint a session JWT for any user id on the server, including
// the owner. A secret the server generates and keeps to itself is the only
// honest answer; deriving one from the token would still be computable by every
// token holder.
func (s *Store) migrateTo16() error {
	if _, err := s.db.Exec(`
CREATE TABLE IF NOT EXISTS deleted_accounts (
  user_id TEXT PRIMARY KEY,
  deleted_at TEXT NOT NULL
);
CREATE TABLE IF NOT EXISTS server_secrets (
  name TEXT PRIMARY KEY,
  secret TEXT NOT NULL,
  created_at TEXT NOT NULL
);`); err != nil {
		return fmt.Errorf("server store: migrate v16: %w", err)
	}
	return nil
}

// migrateTo17 scopes a workspace to the account that owns it.
//
// workspaces.id was a GLOBAL primary key, but workspace ids are minted by the
// client and every fresh install names its first workspace "default". So the
// first account ever to sync claimed that id for the whole server, and every
// other account's first push was refused with `workspace not found` — terminal,
// since the client correctly treats that as a decision rather than a retry. Two
// people on one server, and the second could never sync at all.
//
// The child tables move with it. Leaving snapshots, snapshot_history and
// workspace_blobs keyed on workspace_id alone would only relocate the
// collision: two accounts could then both own "default" while sharing one
// snapshot row between them, which is worse than being refused.
//
// SQLite cannot alter a primary key, so each table is rebuilt and copied. The
// copy is exact — every existing id is globally unique today, so each row maps
// to precisely one (user_id, id) pair and nothing can merge or be dropped. Rows
// whose workspace no longer exists are left behind deliberately: they are
// orphans a foreign key would have removed anyway, and carrying them into a
// table that now requires an owner would fail the copy for everyone.
func (s *Store) migrateTo17() error {
	scoped, err := s.columnExists("snapshots", "user_id")
	if err != nil {
		return fmt.Errorf("server store: migrate v17: %w", err)
	}
	if scoped {
		return nil
	}
	// SQLite's documented procedure for a schema change of this shape: foreign
	// keys OFF, rebuild inside a transaction, verify, then back ON. Two reasons
	// it is required rather than tidy. The child tables reference
	// workspaces(user_id, id), which does not exist as a key until the new
	// workspaces table is renamed into place — with enforcement on, merely
	// CREATEing them fails with "foreign key mismatch". And the copies
	// necessarily reference a parent that is mid-swap.
	//
	// The pragma cannot be set inside a transaction, so it brackets one.
	if _, err := s.db.Exec(`PRAGMA foreign_keys = OFF`); err != nil {
		return fmt.Errorf("server store: migrate v17: disable foreign keys: %w", err)
	}
	defer func() { _, _ = s.db.Exec(`PRAGMA foreign_keys = ON`) }()

	tx, err := s.db.Begin()
	if err != nil {
		return fmt.Errorf("server store: migrate v17: begin: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	for _, stmt := range []string{
		`CREATE TABLE workspaces_v17 (
  id TEXT NOT NULL,
  user_id TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  name TEXT NOT NULL,
  color TEXT NOT NULL DEFAULT '',
  sort INTEGER NOT NULL DEFAULT 0,
  deleted INTEGER NOT NULL DEFAULT 0,
  version INTEGER NOT NULL DEFAULT 0,
  updated_at TEXT NOT NULL,
  device_id TEXT NOT NULL DEFAULT '',
  PRIMARY KEY(user_id, id)
)`,
		`INSERT INTO workspaces_v17(id, user_id, name, color, sort, deleted, version, updated_at, device_id)
SELECT id, user_id, name, color, sort, deleted, version, updated_at, device_id FROM workspaces`,

		`CREATE TABLE snapshots_v17 (
  user_id TEXT NOT NULL,
  workspace_id TEXT NOT NULL,
  dataset_json BLOB NOT NULL,
  version INTEGER NOT NULL,
  updated_at TEXT NOT NULL,
  PRIMARY KEY(user_id, workspace_id),
  FOREIGN KEY(user_id, workspace_id) REFERENCES workspaces(user_id, id) ON DELETE CASCADE DEFERRABLE INITIALLY DEFERRED
)`,
		`INSERT INTO snapshots_v17(user_id, workspace_id, dataset_json, version, updated_at)
SELECT w.user_id, s.workspace_id, s.dataset_json, s.version, s.updated_at
FROM snapshots s JOIN workspaces w ON w.id = s.workspace_id`,

		`CREATE TABLE snapshot_history_v17 (
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  user_id TEXT NOT NULL,
  workspace_id TEXT NOT NULL,
  dataset_json BLOB NOT NULL,
  version INTEGER NOT NULL,
  updated_at TEXT NOT NULL,
  FOREIGN KEY(user_id, workspace_id) REFERENCES workspaces(user_id, id) ON DELETE CASCADE DEFERRABLE INITIALLY DEFERRED
)`,
		`INSERT INTO snapshot_history_v17(id, user_id, workspace_id, dataset_json, version, updated_at)
SELECT h.id, w.user_id, h.workspace_id, h.dataset_json, h.version, h.updated_at
FROM snapshot_history h JOIN workspaces w ON w.id = h.workspace_id`,

		`CREATE TABLE workspace_blobs_v17 (
  user_id TEXT NOT NULL,
  workspace_id TEXT NOT NULL,
  hash TEXT NOT NULL REFERENCES blobs(hash) ON DELETE CASCADE,
  PRIMARY KEY(user_id, workspace_id, hash),
  FOREIGN KEY(user_id, workspace_id) REFERENCES workspaces(user_id, id) ON DELETE CASCADE DEFERRABLE INITIALLY DEFERRED
)`,
		`INSERT INTO workspace_blobs_v17(user_id, workspace_id, hash)
SELECT w.user_id, wb.workspace_id, wb.hash
FROM workspace_blobs wb JOIN workspaces w ON w.id = wb.workspace_id`,

		`DROP TABLE workspace_blobs`,
		`DROP TABLE snapshot_history`,
		`DROP TABLE snapshots`,
		`DROP TABLE workspaces`,
		`ALTER TABLE workspaces_v17 RENAME TO workspaces`,
		`ALTER TABLE snapshots_v17 RENAME TO snapshots`,
		`ALTER TABLE snapshot_history_v17 RENAME TO snapshot_history`,
		`ALTER TABLE workspace_blobs_v17 RENAME TO workspace_blobs`,
		`CREATE INDEX IF NOT EXISTS idx_workspaces_user ON workspaces(user_id, deleted, sort)`,
		`CREATE INDEX IF NOT EXISTS idx_snapshot_history_workspace ON snapshot_history(user_id, workspace_id, version DESC)`,
	} {
		if _, err := tx.Exec(stmt); err != nil {
			return fmt.Errorf("server store: migrate v17: %w", err)
		}
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("server store: migrate v17: commit: %w", err)
	}
	// With enforcement off for the rebuild, this is the only thing that proves
	// the result is actually consistent. A migration that silently produced
	// dangling rows would be discovered much later, by a query returning
	// somebody else's data or none at all.
	rows, err := s.db.Query(`PRAGMA foreign_key_check`)
	if err != nil {
		return fmt.Errorf("server store: migrate v17: foreign key check: %w", err)
	}
	defer func() { _ = rows.Close() }()
	if rows.Next() {
		return fmt.Errorf("server store: migrate v17: rebuilt tables failed the foreign key check")
	}
	if err := rows.Err(); err != nil {
		return fmt.Errorf("server store: migrate v17: foreign key check: %w", err)
	}
	return nil
}

// migrateTo18 links each consumed refresh token to the session that
// replaced it (successor_jti), backing the refresh-reuse grace window
// (SV0.3): a duplicate refresh moments after a rotation — two tabs racing,
// or a retry whose response was lost — can be answered with the successor
// pair instead of revoking the whole session family as if the token had
// been stolen. Only the successor's JTI is stored, never a token: refresh
// tokens are deterministic server-signed JWTs over (user, family, jti,
// expiry), all of which the successor row already holds, so the identical
// token can be re-minted and checked against the stored hash. The database
// keeps its hashes-only property for live credentials.
func (s *Store) migrateTo18() error {
	rows, err := s.db.Query(`SELECT name FROM sqlite_master WHERE type = 'table' AND name = 'refresh_tokens'`)
	if err != nil {
		return fmt.Errorf("server store: migrate v18: inspect refresh_tokens: %w", err)
	}
	hasTable := rows.Next()
	rows.Close()
	if !hasTable {
		// Some v17 databases were created before refresh-token sessions existed.
		// Install the complete current table so the schema remains usable after
		// upgrade, rather than treating the missing table as a failed migration.
		if _, err := s.db.Exec(`CREATE TABLE refresh_tokens (
			jti TEXT PRIMARY KEY,
			family_id TEXT NOT NULL,
			user_id TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
			token_hash TEXT NOT NULL,
			device_label TEXT NOT NULL DEFAULT '',
			expires_at TEXT NOT NULL,
			used_at TEXT NOT NULL DEFAULT '',
			revoked_at TEXT NOT NULL DEFAULT '',
			successor_jti TEXT NOT NULL DEFAULT ''
		);
		CREATE INDEX IF NOT EXISTS idx_refresh_tokens_family ON refresh_tokens(family_id);
		CREATE INDEX IF NOT EXISTS idx_refresh_tokens_user ON refresh_tokens(user_id);`); err != nil {
			return fmt.Errorf("server store: migrate v18: create refresh_tokens: %w", err)
		}
		return nil
	}
	has, err := s.columnExists("refresh_tokens", "successor_jti")
	if err != nil {
		return fmt.Errorf("server store: migrate v18: %w", err)
	}
	if !has {
		if _, err := s.db.Exec(`ALTER TABLE refresh_tokens ADD COLUMN successor_jti TEXT NOT NULL DEFAULT '';`); err != nil {
			return fmt.Errorf("server store: migrate v18: %w", err)
		}
	}
	return nil
}

// columnExists reports whether a table has a column of the given name.
func (s *Store) columnExists(table, column string) (bool, error) {
	rows, err := s.db.Query(`SELECT name FROM pragma_table_info(?)`, table)
	if err != nil {
		return false, err
	}
	defer rows.Close()
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			return false, err
		}
		if name == column {
			return true, nil
		}
	}
	return false, rows.Err()
}

const serverSchemaV1 = `
CREATE TABLE IF NOT EXISTS users (
  id TEXT PRIMARY KEY,
  provider TEXT NOT NULL,
  subject TEXT NOT NULL,
  email TEXT NOT NULL,
  created_at TEXT NOT NULL,
  UNIQUE(provider, subject)
);

CREATE TABLE IF NOT EXISTS workspaces (
  id TEXT NOT NULL,
  user_id TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  name TEXT NOT NULL,
  color TEXT NOT NULL DEFAULT '',
  sort INTEGER NOT NULL DEFAULT 0,
  deleted INTEGER NOT NULL DEFAULT 0,
  version INTEGER NOT NULL DEFAULT 0,
  updated_at TEXT NOT NULL,
  device_id TEXT NOT NULL DEFAULT '',
  PRIMARY KEY(user_id, id)
);
CREATE INDEX IF NOT EXISTS idx_workspaces_user ON workspaces(user_id, deleted, sort);

CREATE TABLE IF NOT EXISTS snapshots (
  user_id TEXT NOT NULL,
  workspace_id TEXT NOT NULL,
  dataset_json BLOB NOT NULL,
  version INTEGER NOT NULL,
  updated_at TEXT NOT NULL,
  PRIMARY KEY(user_id, workspace_id),
  FOREIGN KEY(user_id, workspace_id) REFERENCES workspaces(user_id, id) ON DELETE CASCADE DEFERRABLE INITIALLY DEFERRED
);

CREATE TABLE IF NOT EXISTS snapshot_history (
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  user_id TEXT NOT NULL,
  workspace_id TEXT NOT NULL,
  dataset_json BLOB NOT NULL,
  version INTEGER NOT NULL,
  updated_at TEXT NOT NULL,
  FOREIGN KEY(user_id, workspace_id) REFERENCES workspaces(user_id, id) ON DELETE CASCADE DEFERRABLE INITIALLY DEFERRED
);
CREATE INDEX IF NOT EXISTS idx_snapshot_history_workspace ON snapshot_history(user_id, workspace_id, version DESC);

CREATE TABLE IF NOT EXISTS blobs (
  hash TEXT PRIMARY KEY,
  size INTEGER NOT NULL,
  mime TEXT NOT NULL,
  created_at TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS workspace_blobs (
  user_id TEXT NOT NULL,
  workspace_id TEXT NOT NULL,
  hash TEXT NOT NULL REFERENCES blobs(hash) ON DELETE CASCADE,
  PRIMARY KEY(user_id, workspace_id, hash),
  FOREIGN KEY(user_id, workspace_id) REFERENCES workspaces(user_id, id) ON DELETE CASCADE DEFERRABLE INITIALLY DEFERRED
);

CREATE TABLE IF NOT EXISTS ai_keys (
  user_id TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  provider TEXT NOT NULL,
  ciphertext BLOB NOT NULL,
  nonce BLOB NOT NULL,
  PRIMARY KEY(user_id, provider)
);

CREATE TABLE IF NOT EXISTS usage (
  user_id TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  day TEXT NOT NULL,
  requests INTEGER NOT NULL DEFAULT 0,
  tokens INTEGER NOT NULL DEFAULT 0,
  PRIMARY KEY(user_id, day)
);
`

const serverSchemaV2 = `
CREATE TABLE IF NOT EXISTS audit_events (
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  timestamp TEXT NOT NULL,
  actor_id TEXT NOT NULL,
  action TEXT NOT NULL,
  target_type TEXT NOT NULL,
  target_id TEXT NOT NULL,
  ip TEXT NOT NULL,
  request_id TEXT NOT NULL,
  previous_hash TEXT NOT NULL,
  hash TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_audit_events_id ON audit_events(id);
CREATE INDEX IF NOT EXISTS idx_audit_events_actor ON audit_events(actor_id, id);
`

const serverSchemaV3 = `
CREATE TABLE IF NOT EXISTS refresh_tokens (
  jti TEXT PRIMARY KEY,
  family_id TEXT NOT NULL,
  user_id TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  token_hash TEXT NOT NULL,
  expires_at TEXT NOT NULL,
  used_at TEXT NOT NULL DEFAULT '',
  revoked_at TEXT NOT NULL DEFAULT ''
);
CREATE INDEX IF NOT EXISTS idx_refresh_tokens_family ON refresh_tokens(family_id);
CREATE INDEX IF NOT EXISTS idx_refresh_tokens_user ON refresh_tokens(user_id);
`

const serverSchemaV4 = `
CREATE TABLE IF NOT EXISTS subscriptions (
  user_id TEXT PRIMARY KEY REFERENCES users(id) ON DELETE CASCADE,
  stripe_customer TEXT NOT NULL,
  stripe_subscription TEXT NOT NULL,
  status TEXT NOT NULL,
  plan TEXT NOT NULL,
  current_period_end TEXT NOT NULL,
  trial_end TEXT NOT NULL,
  updated_at TEXT NOT NULL,
  UNIQUE(stripe_customer),
  UNIQUE(stripe_subscription)
);
CREATE INDEX IF NOT EXISTS idx_subscriptions_status ON subscriptions(status);
`

const serverSchemaV5 = `
CREATE TABLE IF NOT EXISTS idempotency_keys (
  user_id TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  route TEXT NOT NULL,
  key TEXT NOT NULL,
  request_hash TEXT NOT NULL,
  response_body BLOB NOT NULL,
  created_at TEXT NOT NULL,
  PRIMARY KEY(user_id, route, key)
);
CREATE INDEX IF NOT EXISTS idx_idempotency_keys_created ON idempotency_keys(created_at);
`

// serverSchemaV6 generalizes the subscriptions table for multiple payment
// providers (Stripe + PayPal): a provider discriminator column and
// provider-neutral customer/subscription id columns, with the uniqueness moved
// to (provider, provider_subscription). A single-column UNIQUE can't be altered
// in place, so the table is rebuilt and existing rows are migrated as 'stripe'.
// Also adds a webhook-event dedupe table so replayed provider webhooks are
// applied at most once.
const serverSchemaV6 = `
CREATE TABLE subscriptions_v6 (
  user_id TEXT PRIMARY KEY REFERENCES users(id) ON DELETE CASCADE,
  provider TEXT NOT NULL DEFAULT 'stripe',
  provider_customer TEXT NOT NULL,
  provider_subscription TEXT NOT NULL,
  status TEXT NOT NULL,
  plan TEXT NOT NULL,
  current_period_end TEXT NOT NULL,
  trial_end TEXT NOT NULL,
  updated_at TEXT NOT NULL,
  UNIQUE(provider, provider_customer),
  UNIQUE(provider, provider_subscription)
);
INSERT INTO subscriptions_v6(user_id, provider, provider_customer, provider_subscription, status, plan, current_period_end, trial_end, updated_at)
  SELECT user_id, 'stripe', stripe_customer, stripe_subscription, status, plan, current_period_end, trial_end, updated_at FROM subscriptions;
DROP TABLE subscriptions;
ALTER TABLE subscriptions_v6 RENAME TO subscriptions;
CREATE INDEX IF NOT EXISTS idx_subscriptions_status ON subscriptions(status);

CREATE TABLE IF NOT EXISTS webhook_events (
  provider TEXT NOT NULL,
  event_id TEXT NOT NULL,
  received_at TEXT NOT NULL,
  PRIMARY KEY(provider, event_id)
);
CREATE INDEX IF NOT EXISTS idx_webhook_events_received ON webhook_events(received_at);
`

// serverSchemaV7 adds an operator suspension marker to users. NULL means active;
// a timestamp means the account is suspended (as of that time). Suspension blocks
// new OAuth sessions and denies the cloud entitlement without deleting any data.
const serverSchemaV7 = `
ALTER TABLE users ADD COLUMN suspended_at TEXT NOT NULL DEFAULT '';
`
