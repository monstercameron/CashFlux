// SPDX-License-Identifier: MIT

package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/monstercameron/CashFlux/internal/auditlog"
	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/customfields"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/rules"
	"github.com/monstercameron/CashFlux/internal/workflow"
	_ "github.com/ncruces/go-sqlite3/driver" // registers the pure-Go "sqlite3" driver (embeds SQLite via wazero)
)

// SQLiteStore is an in-memory, pure-Go SQLite-backed store. Each entity is kept
// as a JSON document keyed by id, which keeps ingress (Load) and egress
// (Snapshot) clean and round-trippable while still giving us SQL on top.
type SQLiteStore struct {
	db                   *sql.DB
	revision             atomic.Uint64
	contentRevision      atomic.Uint64
	captureReady         bool
	debtSchemaReady      bool
	debtCaptureReady     bool
	transferCleanupReady bool
	auditIndexChecked    bool
	setupMu              sync.Mutex // guards the three Ready fields after NewMemory
	unitsFollower        atomic.Pointer[func(currency.Units)]
	known                knownCursor   // guarded by holding the connection, see reading
	page                 pageStatement // likewise

	commitsMu sync.Mutex
	commits   []commitRange // of CommitAt, oldest first, until PruneChanges
	followUps []commitRange // of MarkFollowUps, likewise
}

const sqliteSchema = `
CREATE TABLE IF NOT EXISTS members      (id TEXT PRIMARY KEY, data TEXT NOT NULL);
CREATE TABLE IF NOT EXISTS accounts     (id TEXT PRIMARY KEY, data TEXT NOT NULL);
CREATE TABLE IF NOT EXISTS categories   (id TEXT PRIMARY KEY, data TEXT NOT NULL);
CREATE TABLE IF NOT EXISTS transactions (id TEXT PRIMARY KEY, data TEXT NOT NULL);
CREATE TABLE IF NOT EXISTS transfer_operations (id TEXT PRIMARY KEY, data TEXT NOT NULL);
CREATE TABLE IF NOT EXISTS budgets      (id TEXT PRIMARY KEY, data TEXT NOT NULL);
CREATE TABLE IF NOT EXISTS goals        (id TEXT PRIMARY KEY, data TEXT NOT NULL);
CREATE TABLE IF NOT EXISTS holdings     (id TEXT PRIMARY KEY, data TEXT NOT NULL);
CREATE TABLE IF NOT EXISTS realizedsales (id TEXT PRIMARY KEY, data TEXT NOT NULL);
CREATE TABLE IF NOT EXISTS balance_snapshots (id TEXT PRIMARY KEY, data TEXT NOT NULL);
CREATE TABLE IF NOT EXISTS tasks        (id TEXT PRIMARY KEY, data TEXT NOT NULL);
CREATE TABLE IF NOT EXISTS customfielddefs (id TEXT PRIMARY KEY, data TEXT NOT NULL);
CREATE TABLE IF NOT EXISTS rules        (id TEXT PRIMARY KEY, data TEXT NOT NULL);
CREATE TABLE IF NOT EXISTS documents    (id TEXT PRIMARY KEY, data TEXT NOT NULL);
CREATE TABLE IF NOT EXISTS savedinsights (id TEXT PRIMARY KEY, data TEXT NOT NULL);
CREATE TABLE IF NOT EXISTS conversations (id TEXT PRIMARY KEY, data TEXT NOT NULL);
CREATE TABLE IF NOT EXISTS recurring    (id TEXT PRIMARY KEY, data TEXT NOT NULL);
CREATE TABLE IF NOT EXISTS allocprofiles (id TEXT PRIMARY KEY, data TEXT NOT NULL);
CREATE TABLE IF NOT EXISTS formulas     (id TEXT PRIMARY KEY, data TEXT NOT NULL);
CREATE TABLE IF NOT EXISTS plans        (id TEXT PRIMARY KEY, data TEXT NOT NULL);
CREATE TABLE IF NOT EXISTS custompages  (id TEXT PRIMARY KEY, data TEXT NOT NULL);
CREATE TABLE IF NOT EXISTS placements   (id TEXT PRIMARY KEY, data TEXT NOT NULL);
CREATE TABLE IF NOT EXISTS molecules    (id TEXT PRIMARY KEY, data TEXT NOT NULL);
CREATE TABLE IF NOT EXISTS artifacts    (id TEXT PRIMARY KEY, data TEXT NOT NULL);
CREATE TABLE IF NOT EXISTS workflows    (id TEXT PRIMARY KEY, data TEXT NOT NULL);
CREATE TABLE IF NOT EXISTS workflowruns (id TEXT PRIMARY KEY, data TEXT NOT NULL);
CREATE TABLE IF NOT EXISTS sharedexpenses (id TEXT PRIMARY KEY, data TEXT NOT NULL);
CREATE TABLE IF NOT EXISTS settlements  (id TEXT PRIMARY KEY, data TEXT NOT NULL);
CREATE TABLE IF NOT EXISTS earmarks         (id TEXT PRIMARY KEY, data TEXT NOT NULL);
CREATE TABLE IF NOT EXISTS txnlinks            (id TEXT PRIMARY KEY, data TEXT NOT NULL);
CREATE TABLE IF NOT EXISTS events              (id TEXT PRIMARY KEY, data TEXT NOT NULL);
CREATE TABLE IF NOT EXISTS accountgroups       (id TEXT PRIMARY KEY, data TEXT NOT NULL);
CREATE TABLE IF NOT EXISTS payeealiases        (id TEXT PRIMARY KEY, data TEXT NOT NULL);
CREATE TABLE IF NOT EXISTS subcancellations  (id TEXT PRIMARY KEY, data TEXT NOT NULL);
CREATE TABLE IF NOT EXISTS subignores        (id TEXT PRIMARY KEY, data TEXT NOT NULL);
CREATE TABLE IF NOT EXISTS institutions       (id TEXT PRIMARY KEY, data TEXT NOT NULL);
CREATE TABLE IF NOT EXISTS sweeprules          (id TEXT PRIMARY KEY, data TEXT NOT NULL);
CREATE TABLE IF NOT EXISTS settings          (id TEXT PRIMARY KEY, data TEXT NOT NULL);
CREATE TABLE IF NOT EXISTS audit_log         (id TEXT PRIMARY KEY, data TEXT NOT NULL);
CREATE TABLE IF NOT EXISTS appkv             (k TEXT PRIMARY KEY, v TEXT NOT NULL);
CREATE TABLE IF NOT EXISTS settingskv        (k TEXT PRIMARY KEY, v TEXT NOT NULL);
`

var memoryInitSQL = sync.OnceValue(func() string {
	var b strings.Builder
	b.Grow(32768)
	b.WriteString("BEGIN;\n")
	b.WriteString(sqliteSchema)
	b.WriteString("\n")
	b.WriteString(auditIndexSchemaSQL)
	b.WriteString("\n")
	b.WriteString(transferReceiptCleanupTriggerSQL)
	b.WriteString(";\n")
	b.WriteString(`CREATE TEMP TABLE store_change_journal (
 seq INTEGER PRIMARY KEY AUTOINCREMENT, table_name TEXT NOT NULL,
 record_id TEXT NOT NULL, before_value TEXT, after_value TEXT);
CREATE TEMP TABLE store_capture_meta (pruned INTEGER NOT NULL);
INSERT INTO store_capture_meta VALUES(0);
`)
	for _, table := range allRecordTables() {
		if table.name == "debt_payment_links" || table.name == "debt_payee_rules" || table.name == "debt_payment_link_txns" {
			continue
		}
		b.WriteString(tableCaptureSQL(table))
	}
	b.WriteString("COMMIT;\n")
	return b.String()
})

// NewMemory opens a fresh in-memory SQLite database and creates the schema. A
// single connection is pinned so the in-memory database is shared across calls.
func NewMemory() (*SQLiteStore, error) {
	db, err := sql.Open("sqlite3", ":memory:")
	if err != nil {
		return nil, fmt.Errorf("store: open: %w", err)
	}
	db.SetMaxOpenConns(1)
	// TEMP tables, triggers, and statement journals must remain in memory in
	// browser builds, where SQLite cannot create its usual /tmp backing files.
	if _, err := db.Exec("PRAGMA temp_store=MEMORY; PRAGMA locking_mode=EXCLUSIVE"); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("store: configure temporary storage: %w", err)
	}
	if _, err := db.Exec(memoryInitSQL()); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("store: schema: %w", err)
	}
	return &SQLiteStore{
		db:                   db,
		captureReady:         true,
		transferCleanupReady: true,
	}, nil
}

// Close releases the database.
func (s *SQLiteStore) Close() error {
	return errors.Join(s.forgetPage(), s.db.Close())
}

// CheckReady performs a minimal database read so revision-cached callers can
// distinguish a live but unchanged store from a closed or otherwise unavailable
// source without reloading a full table.
func (s *SQLiteStore) CheckReady() error {
	if s == nil || s.db == nil {
		return fmt.Errorf("store: database unavailable")
	}
	var one int
	if err := s.db.QueryRow("SELECT 1").Scan(&one); err != nil {
		return fmt.Errorf("store: readiness check: %w", err)
	}
	return nil
}

const insertBatchSize = 100

var batchValues2 = func() [insertBatchSize + 1]string {
	var out [insertBatchSize + 1]string
	var b strings.Builder
	for i := 1; i <= insertBatchSize; i++ {
		if i > 1 {
			b.WriteByte(',')
		}
		b.WriteString("(?,?)")
		out[i] = b.String()
	}
	return out
}()

func replaceRows[T any](tx *sql.Tx, table string, items []T, idOf func(T) string, fresh bool) error {
	if !fresh {
		if _, err := tx.Exec("DELETE FROM " + table); err != nil {
			return err
		}
	}
	if len(items) == 0 {
		return nil
	}
	prefix := "INSERT INTO " + table + "(id, data) VALUES "
	var args [insertBatchSize * 2]any
	for start := 0; start < len(items); start += insertBatchSize {
		end := min(start+insertBatchSize, len(items))
		chunk := items[start:end]
		for i, it := range chunk {
			data, err := json.Marshal(it)
			if err != nil {
				return err
			}
			args[2*i] = idOf(it)
			args[2*i+1] = string(data)
		}
		if _, err := tx.Exec(prefix+batchValues2[len(chunk)], args[:2*len(chunk)]...); err != nil {
			return err
		}
	}
	return nil
}

func loadRows[T any](db *sql.DB, table string) ([]T, error) {
	return queryRows[T](db, "SELECT data FROM "+table+" ORDER BY id")
}

// Load replaces all stored data with the given dataset (clean ingress).
func (s *SQLiteStore) Load(ds Dataset) error {
	ds, err := normalized(ds)
	if err != nil {
		return err
	}
	_, err = s.loadPreparedRowsAt(ds, false, 0)
	return err
}

// LoadAt is Load gated on the store's change cursor still equalling base inside the same
// write transaction. It fails with ErrStaleCommit without writing if any commit intervened,
// and otherwise returns the exact in-transaction change cursor after the load.
func (s *SQLiteStore) LoadAt(ds Dataset, base uint64) (uint64, error) {
	ds, err := normalized(ds)
	if err != nil {
		return 0, err
	}
	return s.loadPreparedRowsAt(ds, true, base)
}

// normalized brings what earlier versions wrote differently into the form of this one.
func normalized(ds Dataset) (Dataset, error) {
	ds, err := backfillLiabilitySigns(migrateLegacyRuleSemantics(ds))
	if err != nil {
		return Dataset{}, err
	}
	return nameRecurring(backfillBudgetCurrencies(backfillLegacyTransferGroups(ds))), nil
}

// LoadPrepared persists a dataset returned by PrepareDataset without repeating
// its already completed validation and normalization passes. The device-local
// credential is supplied separately so import data cannot adopt another key.
func (s *SQLiteStore) LoadPrepared(prepared *PreparedDataset, deviceOpenAIKey string) error {
	if prepared == nil || !prepared.valid {
		return fmt.Errorf("store: dataset has not been prepared")
	}
	ds := prepared.dataset
	ds.Settings.OpenAIKey = deviceOpenAIKey
	_, err := s.loadPreparedRowsAt(ds, false, 0)
	return err
}

// loadPreparedRowsAt persists an already-normalized dataset. Only Load, LoadAt and
// LoadPrepared call this helper after applying their respective ingress rules.
func (s *SQLiteStore) loadPreparedRowsAt(ds Dataset, atCursor bool, base uint64) (uint64, error) {
	if err := s.ensureDebtPaymentSchema(); err != nil {
		return 0, err
	}
	tx, err := s.db.Begin()
	if err != nil {
		return 0, err
	}
	defer func() { _ = tx.Rollback() }()
	// The triggers journal every write to every table, so a journal that never moved proves that
	// there is nothing to clear.
	cursor, err := changeCursor(context.Background(), tx)
	if err != nil {
		return 0, err
	}
	if atCursor && cursor != base {
		return 0, ErrStaleCommit
	}
	if err := s.writeDatasetRows(tx, ds, cursor == 0); err != nil {
		return 0, err
	}
	after, err := changeCursor(context.Background(), tx)
	if err != nil {
		return 0, err
	}
	if err := tx.Commit(); err != nil {
		return 0, err
	}
	// A full load replaces the entire dataset, so advance the mutation revision —
	// same reasoning as Wipe (§1.6). Undo/redo, sample-load, and import all funnel
	// through here, and revision-keyed memoization (read-accessor caches, derived
	// views such as the dashboard selectors) must invalidate when the whole dataset
	// is swapped underneath them, otherwise they serve stale rows.
	s.tellUnits()
	s.markMutation()
	return after, nil
}

func (s *SQLiteStore) writeDatasetRows(tx *sql.Tx, ds Dataset, fresh bool) error {

	if err := replaceRows(tx, "members", ds.Members, func(m domain.Member) string { return m.ID }, fresh); err != nil {
		return err
	}
	if err := replaceRows(tx, "accounts", ds.Accounts, func(a domain.Account) string { return a.ID }, fresh); err != nil {
		return err
	}
	if err := replaceRows(tx, "categories", ds.Categories, func(c domain.Category) string { return c.ID }, fresh); err != nil {
		return err
	}
	if err := replaceRows(tx, "transactions", ds.Transactions, func(t domain.Transaction) string { return t.ID }, fresh); err != nil {
		return err
	}
	if err := replaceRows(tx, "budgets", ds.Budgets, func(b domain.Budget) string { return b.ID }, fresh); err != nil {
		return err
	}
	if err := replaceRows(tx, "goals", ds.Goals, func(g domain.Goal) string { return g.ID }, fresh); err != nil {
		return err
	}
	if err := replaceRows(tx, "realizedsales", ds.RealizedSales, func(r domain.RealizedSale) string { return r.ID }, fresh); err != nil {
		return err
	}
	if err := replaceRows(tx, "holdings", ds.Holdings, func(h domain.Holding) string { return h.ID }, fresh); err != nil {
		return err
	}
	if err := replaceRows(tx, "balance_snapshots", ds.BalanceSnapshots, func(s domain.BalanceSnapshot) string { return s.ID }, fresh); err != nil {
		return err
	}
	if err := replaceRows(tx, "tasks", ds.Tasks, func(t domain.Task) string { return t.ID }, fresh); err != nil {
		return err
	}
	if err := replaceRows(tx, "customfielddefs", ds.CustomFields, func(d customfields.Def) string { return d.ID }, fresh); err != nil {
		return err
	}
	if err := replaceRows(tx, "rules", ds.Rules, func(r rules.Rule) string { return r.ID }, fresh); err != nil {
		return err
	}
	if err := replaceRows(tx, "documents", ds.Documents, func(d domain.Document) string { return d.ID }, fresh); err != nil {
		return err
	}
	if err := replaceRows(tx, "savedinsights", ds.SavedInsights, func(s domain.SavedInsight) string { return s.ID }, fresh); err != nil {
		return err
	}
	if err := replaceRows(tx, "conversations", ds.Conversations, func(c domain.Conversation) string { return c.ID }, fresh); err != nil {
		return err
	}
	if err := replaceRows(tx, "recurring", ds.Recurring, func(r domain.Recurring) string { return r.ID }, fresh); err != nil {
		return err
	}
	if err := replaceRows(tx, "allocprofiles", ds.AllocProfiles, func(p domain.AllocationProfile) string { return p.ID }, fresh); err != nil {
		return err
	}
	if err := replaceRows(tx, "formulas", ds.Formulas, func(f domain.Formula) string { return f.ID }, fresh); err != nil {
		return err
	}
	if err := replaceRows(tx, "plans", ds.Plans, func(p domain.Plan) string { return p.ID }, fresh); err != nil {
		return err
	}
	if err := replaceRows(tx, "custompages", ds.CustomPages, func(p domain.CustomPage) string { return p.ID }, fresh); err != nil {
		return err
	}
	if err := replaceRows(tx, "placements", ds.Placements, placementKey, fresh); err != nil {
		return err
	}
	if err := replaceRows(tx, "molecules", ds.Molecules, func(m domain.Molecule) string { return m.Name }, fresh); err != nil {
		return err
	}
	if err := replaceRows(tx, "artifacts", ds.Artifacts, func(a domain.Artifact) string { return a.ID }, fresh); err != nil {
		return err
	}
	if err := replaceRows(tx, "workflows", ds.Workflows, func(w workflow.Workflow) string { return w.ID }, fresh); err != nil {
		return err
	}
	if err := replaceRows(tx, "workflowruns", ds.WorkflowRuns, func(r workflow.Run) string { return r.ID }, fresh); err != nil {
		return err
	}
	if err := replaceRows(tx, "sharedexpenses", ds.SharedExpenses, func(e domain.SharedExpense) string { return e.ID }, fresh); err != nil {
		return err
	}
	if err := replaceRows(tx, "settlements", ds.Settlements, func(s domain.Settlement) string { return s.ID }, fresh); err != nil {
		return err
	}
	if err := replaceRows(tx, "earmarks", ds.Earmarks, func(e domain.Earmark) string { return e.ID }, fresh); err != nil {
		return err
	}
	if err := replaceRows(tx, "txnlinks", ds.TxnLinks, func(l domain.TxnLink) string { return l.ID }, fresh); err != nil {
		return err
	}
	if err := replaceRows(tx, "events", ds.Events, func(e domain.Event) string { return e.ID }, fresh); err != nil {
		return err
	}
	if err := replaceRows(tx, "accountgroups", ds.AccountGroups, func(g domain.AccountGroup) string { return g.ID }, fresh); err != nil {
		return err
	}
	if err := replaceRows(tx, "sweeprules", ds.SweepRules, func(r domain.SweepRule) string { return r.ID }, fresh); err != nil {
		return err
	}
	if err := replaceRows(tx, "payeealiases", ds.PayeeAliases, func(p domain.PayeeAlias) string { return p.ID }, fresh); err != nil {
		return err
	}
	if err := replaceRows(tx, "subcancellations", ds.SubscriptionCancellations, func(c domain.SubscriptionCancellation) string { return c.ID }, fresh); err != nil {
		return err
	}
	if err := replaceRows(tx, "subignores", ds.SubscriptionIgnores, func(ig domain.SubscriptionIgnore) string { return ig.ID }, fresh); err != nil {
		return err
	}
	if err := replaceRows(tx, "debt_payment_links", ds.DebtPaymentLinks, func(link domain.DebtPaymentLink) string { return link.ID }, fresh); err != nil {
		return err
	}
	if !fresh {
		if _, err := tx.Exec("DELETE FROM debt_payment_link_txns"); err != nil {
			return err
		}
	}
	for _, link := range ds.DebtPaymentLinks {
		for _, transactionID := range link.TransactionIDs {
			if transactionID == "" {
				return fmt.Errorf("store: debt-payment link %q has an empty transaction id", link.ID)
			}
			if _, err := tx.Exec("INSERT INTO debt_payment_link_txns(link_id, txn_id) VALUES(?, ?)", link.ID, transactionID); err != nil {
				return fmt.Errorf("store: add transaction %q to debt-payment link %q: %w", transactionID, link.ID, err)
			}
		}
	}
	if err := replaceRows(tx, "debt_payee_rules", ds.DebtPayeeRules, func(rule domain.DebtPayeeRule) string { return rule.ID }, fresh); err != nil {
		return err
	}
	if err := replaceRows(tx, "institutions", ds.Institutions, func(in domain.Institution) string { return in.ID }, fresh); err != nil {
		return err
	}
	if err := replaceRows(tx, "audit_log", ds.AuditEntries, func(e auditlog.Entry) string { return e.ID }, fresh); err != nil {
		return err
	}
	if err := resetAuditIndexAfterLoadTx(tx, ds.AuditEntries); err != nil {
		return err
	}

	settingsData, err := json.Marshal(ds.Settings)
	if err != nil {
		return err
	}
	if !fresh {
		if _, err := tx.Exec("DELETE FROM settings"); err != nil {
			return err
		}
	}
	if _, err := tx.Exec("INSERT INTO settings(id, data) VALUES('app', ?)", string(settingsData)); err != nil {
		return err
	}
	// App/UI key-value state.
	if err := replaceKVTable(tx, "appkv", ds.KV, fresh); err != nil {
		return err
	}
	if err := replaceKVTable(tx, "settingskv", ds.SettingsKV, fresh); err != nil {
		return err
	}
	if err := s.replaceTransferReceipts(tx, ds.TransferOperations, fresh); err != nil {
		return err
	}
	return nil
}

// Snapshot reads the entire dataset back out (clean egress).
func (s *SQLiteStore) Snapshot() (Dataset, error) {
	if err := s.ensureDebtPaymentSchema(); err != nil {
		return Dataset{}, err
	}
	var ds Dataset
	var err error
	if ds.TransferOperations, err = s.transferReceipts(); err != nil {
		return Dataset{}, err
	}
	if ds.Members, err = loadRows[domain.Member](s.db, "members"); err != nil {
		return Dataset{}, err
	}
	if ds.Accounts, err = loadRows[domain.Account](s.db, "accounts"); err != nil {
		return Dataset{}, err
	}
	if ds.Categories, err = loadRows[domain.Category](s.db, "categories"); err != nil {
		return Dataset{}, err
	}
	if ds.Transactions, err = loadRows[domain.Transaction](s.db, "transactions"); err != nil {
		return Dataset{}, err
	}
	if ds.Budgets, err = loadRows[domain.Budget](s.db, "budgets"); err != nil {
		return Dataset{}, err
	}
	if ds.Goals, err = loadRows[domain.Goal](s.db, "goals"); err != nil {
		return Dataset{}, err
	}
	if ds.RealizedSales, err = loadRows[domain.RealizedSale](s.db, "realizedsales"); err != nil {
		return ds, err
	}
	if ds.Holdings, err = loadRows[domain.Holding](s.db, "holdings"); err != nil {
		return Dataset{}, err
	}
	if ds.BalanceSnapshots, err = loadRows[domain.BalanceSnapshot](s.db, "balance_snapshots"); err != nil {
		return Dataset{}, err
	}
	if ds.Tasks, err = loadRows[domain.Task](s.db, "tasks"); err != nil {
		return Dataset{}, err
	}
	if ds.CustomFields, err = loadRows[customfields.Def](s.db, "customfielddefs"); err != nil {
		return Dataset{}, err
	}
	if ds.Rules, err = loadRows[rules.Rule](s.db, "rules"); err != nil {
		return Dataset{}, err
	}
	if ds.Documents, err = loadRows[domain.Document](s.db, "documents"); err != nil {
		return Dataset{}, err
	}
	if ds.SavedInsights, err = loadRows[domain.SavedInsight](s.db, "savedinsights"); err != nil {
		return Dataset{}, err
	}
	if ds.Conversations, err = loadRows[domain.Conversation](s.db, "conversations"); err != nil {
		return Dataset{}, err
	}
	if ds.Recurring, err = loadRows[domain.Recurring](s.db, "recurring"); err != nil {
		return Dataset{}, err
	}
	if ds.AllocProfiles, err = loadRows[domain.AllocationProfile](s.db, "allocprofiles"); err != nil {
		return Dataset{}, err
	}
	if ds.Formulas, err = loadRows[domain.Formula](s.db, "formulas"); err != nil {
		return Dataset{}, err
	}
	if ds.Plans, err = loadRows[domain.Plan](s.db, "plans"); err != nil {
		return Dataset{}, err
	}
	if ds.CustomPages, err = loadRows[domain.CustomPage](s.db, "custompages"); err != nil {
		return Dataset{}, err
	}
	if ds.Placements, err = loadRows[domain.Placement](s.db, "placements"); err != nil {
		return Dataset{}, err
	}
	if ds.Molecules, err = loadRows[domain.Molecule](s.db, "molecules"); err != nil {
		return Dataset{}, err
	}
	if ds.Artifacts, err = loadRows[domain.Artifact](s.db, "artifacts"); err != nil {
		return Dataset{}, err
	}
	if ds.Workflows, err = loadRows[workflow.Workflow](s.db, "workflows"); err != nil {
		return Dataset{}, err
	}
	if ds.WorkflowRuns, err = loadRows[workflow.Run](s.db, "workflowruns"); err != nil {
		return Dataset{}, err
	}
	if ds.SharedExpenses, err = loadRows[domain.SharedExpense](s.db, "sharedexpenses"); err != nil {
		return Dataset{}, err
	}
	if ds.Settlements, err = loadRows[domain.Settlement](s.db, "settlements"); err != nil {
		return Dataset{}, err
	}
	if ds.Earmarks, err = loadRows[domain.Earmark](s.db, "earmarks"); err != nil {
		return Dataset{}, err
	}
	if ds.TxnLinks, err = loadRows[domain.TxnLink](s.db, "txnlinks"); err != nil {
		return Dataset{}, err
	}
	if ds.Events, err = loadRows[domain.Event](s.db, "events"); err != nil {
		return Dataset{}, err
	}
	if ds.AccountGroups, err = loadRows[domain.AccountGroup](s.db, "accountgroups"); err != nil {
		return Dataset{}, err
	}
	if ds.SweepRules, err = loadRows[domain.SweepRule](s.db, "sweeprules"); err != nil {
		return Dataset{}, err
	}
	if ds.PayeeAliases, err = loadRows[domain.PayeeAlias](s.db, "payeealiases"); err != nil {
		return Dataset{}, err
	}
	if ds.SubscriptionCancellations, err = loadRows[domain.SubscriptionCancellation](s.db, "subcancellations"); err != nil {
		return Dataset{}, err
	}
	if ds.Institutions, err = loadRows[domain.Institution](s.db, "institutions"); err != nil {
		return Dataset{}, err
	}
	if ds.SubscriptionIgnores, err = loadRows[domain.SubscriptionIgnore](s.db, "subignores"); err != nil {
		return Dataset{}, err
	}
	if ds.DebtPaymentLinks, err = loadRows[domain.DebtPaymentLink](s.db, "debt_payment_links"); err != nil {
		return Dataset{}, err
	}
	if ds.DebtPayeeRules, err = loadRows[domain.DebtPayeeRule](s.db, "debt_payee_rules"); err != nil {
		return Dataset{}, err
	}
	// Audit log entries ordered oldest-first for consistent round-trips.
	if ds.AuditEntries, err = loadRows[auditlog.Entry](s.db, "audit_log"); err != nil {
		return Dataset{}, err
	}
	// App/UI key-value state (dashboard layout, filters, the activity feed, …) —
	// ported off scattered localStorage so it lives in the one SQLite dataset.
	if ds.KV, err = loadKV(s.db); err != nil {
		return Dataset{}, err
	}
	// Config/preferences ported off localStorage (preserved by a wipe).
	if ds.SettingsKV, err = loadSettingsKV(s.db); err != nil {
		return Dataset{}, err
	}

	var settingsData string
	row := s.db.QueryRow("SELECT data FROM settings WHERE id = 'app'")
	if err := row.Scan(&settingsData); err != nil {
		if !errors.Is(err, sql.ErrNoRows) {
			return Dataset{}, err
		}
	} else if err := json.Unmarshal([]byte(settingsData), &ds.Settings); err != nil {
		return Dataset{}, err
	}

	ds.SchemaVersion = SchemaVersion
	return ds, nil
}
