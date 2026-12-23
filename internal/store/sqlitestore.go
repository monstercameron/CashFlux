// SPDX-License-Identifier: MIT

package store

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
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
	db               *sql.DB
	revision         atomic.Uint64
	contentRevision  atomic.Uint64
	captureReady     bool
	debtCaptureReady bool
	unitsFollower    atomic.Pointer[func(currency.Units)]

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
	if _, err := db.Exec("PRAGMA temp_store=MEMORY"); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("store: configure temporary storage: %w", err)
	}
	if _, err := db.Exec(sqliteSchema); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("store: schema: %w", err)
	}
	s := &SQLiteStore{db: db}
	if err := s.installChangeCapture(); err != nil {
		_ = db.Close()
		return nil, err
	}
	return s, nil
}

// Close releases the database.
func (s *SQLiteStore) Close() error { return s.db.Close() }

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

func replaceRows[T any](tx *sql.Tx, table string, items []T, idOf func(T) string) error {
	if _, err := tx.Exec("DELETE FROM " + table); err != nil {
		return err
	}
	stmt, err := tx.Prepare("INSERT INTO " + table + "(id, data) VALUES(?, ?)")
	if err != nil {
		return err
	}
	defer stmt.Close()
	for _, it := range items {
		data, err := json.Marshal(it)
		if err != nil {
			return err
		}
		if _, err := stmt.Exec(idOf(it), string(data)); err != nil {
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
	return s.loadPreparedRows(ds)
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
	return s.loadPreparedRows(ds)
}

// loadPreparedRows persists an already-normalized dataset. Only Load and
// LoadPrepared call this helper after applying their respective ingress rules.
func (s *SQLiteStore) loadPreparedRows(ds Dataset) error {
	if err := s.ensureDebtPaymentSchema(); err != nil {
		return err
	}
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	if err := replaceRows(tx, "members", ds.Members, func(m domain.Member) string { return m.ID }); err != nil {
		return err
	}
	if err := replaceRows(tx, "accounts", ds.Accounts, func(a domain.Account) string { return a.ID }); err != nil {
		return err
	}
	if err := replaceRows(tx, "categories", ds.Categories, func(c domain.Category) string { return c.ID }); err != nil {
		return err
	}
	if err := replaceRows(tx, "transactions", ds.Transactions, func(t domain.Transaction) string { return t.ID }); err != nil {
		return err
	}
	if err := replaceRows(tx, "budgets", ds.Budgets, func(b domain.Budget) string { return b.ID }); err != nil {
		return err
	}
	if err := replaceRows(tx, "goals", ds.Goals, func(g domain.Goal) string { return g.ID }); err != nil {
		return err
	}
	if err := replaceRows(tx, "realizedsales", ds.RealizedSales, func(r domain.RealizedSale) string { return r.ID }); err != nil {
		return err
	}
	if err := replaceRows(tx, "holdings", ds.Holdings, func(h domain.Holding) string { return h.ID }); err != nil {
		return err
	}
	if err := replaceRows(tx, "balance_snapshots", ds.BalanceSnapshots, func(s domain.BalanceSnapshot) string { return s.ID }); err != nil {
		return err
	}
	if err := replaceRows(tx, "tasks", ds.Tasks, func(t domain.Task) string { return t.ID }); err != nil {
		return err
	}
	if err := replaceRows(tx, "customfielddefs", ds.CustomFields, func(d customfields.Def) string { return d.ID }); err != nil {
		return err
	}
	if err := replaceRows(tx, "rules", ds.Rules, func(r rules.Rule) string { return r.ID }); err != nil {
		return err
	}
	if err := replaceRows(tx, "documents", ds.Documents, func(d domain.Document) string { return d.ID }); err != nil {
		return err
	}
	if err := replaceRows(tx, "savedinsights", ds.SavedInsights, func(s domain.SavedInsight) string { return s.ID }); err != nil {
		return err
	}
	if err := replaceRows(tx, "conversations", ds.Conversations, func(c domain.Conversation) string { return c.ID }); err != nil {
		return err
	}
	if err := replaceRows(tx, "recurring", ds.Recurring, func(r domain.Recurring) string { return r.ID }); err != nil {
		return err
	}
	if err := replaceRows(tx, "allocprofiles", ds.AllocProfiles, func(p domain.AllocationProfile) string { return p.ID }); err != nil {
		return err
	}
	if err := replaceRows(tx, "formulas", ds.Formulas, func(f domain.Formula) string { return f.ID }); err != nil {
		return err
	}
	if err := replaceRows(tx, "plans", ds.Plans, func(p domain.Plan) string { return p.ID }); err != nil {
		return err
	}
	if err := replaceRows(tx, "custompages", ds.CustomPages, func(p domain.CustomPage) string { return p.ID }); err != nil {
		return err
	}
	if err := replaceRows(tx, "placements", ds.Placements, placementKey); err != nil {
		return err
	}
	if err := replaceRows(tx, "molecules", ds.Molecules, func(m domain.Molecule) string { return m.Name }); err != nil {
		return err
	}
	if err := replaceRows(tx, "artifacts", ds.Artifacts, func(a domain.Artifact) string { return a.ID }); err != nil {
		return err
	}
	if err := replaceRows(tx, "workflows", ds.Workflows, func(w workflow.Workflow) string { return w.ID }); err != nil {
		return err
	}
	if err := replaceRows(tx, "workflowruns", ds.WorkflowRuns, func(r workflow.Run) string { return r.ID }); err != nil {
		return err
	}
	if err := replaceRows(tx, "sharedexpenses", ds.SharedExpenses, func(e domain.SharedExpense) string { return e.ID }); err != nil {
		return err
	}
	if err := replaceRows(tx, "settlements", ds.Settlements, func(s domain.Settlement) string { return s.ID }); err != nil {
		return err
	}
	if err := replaceRows(tx, "earmarks", ds.Earmarks, func(e domain.Earmark) string { return e.ID }); err != nil {
		return err
	}
	if err := replaceRows(tx, "txnlinks", ds.TxnLinks, func(l domain.TxnLink) string { return l.ID }); err != nil {
		return err
	}
	if err := replaceRows(tx, "events", ds.Events, func(e domain.Event) string { return e.ID }); err != nil {
		return err
	}
	if err := replaceRows(tx, "accountgroups", ds.AccountGroups, func(g domain.AccountGroup) string { return g.ID }); err != nil {
		return err
	}
	if err := replaceRows(tx, "sweeprules", ds.SweepRules, func(r domain.SweepRule) string { return r.ID }); err != nil {
		return err
	}
	if err := replaceRows(tx, "payeealiases", ds.PayeeAliases, func(p domain.PayeeAlias) string { return p.ID }); err != nil {
		return err
	}
	if err := replaceRows(tx, "subcancellations", ds.SubscriptionCancellations, func(c domain.SubscriptionCancellation) string { return c.ID }); err != nil {
		return err
	}
	if err := replaceRows(tx, "subignores", ds.SubscriptionIgnores, func(ig domain.SubscriptionIgnore) string { return ig.ID }); err != nil {
		return err
	}
	if err := replaceRows(tx, "debt_payment_links", ds.DebtPaymentLinks, func(link domain.DebtPaymentLink) string { return link.ID }); err != nil {
		return err
	}
	if _, err := tx.Exec("DELETE FROM debt_payment_link_txns"); err != nil {
		return err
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
	if err := replaceRows(tx, "debt_payee_rules", ds.DebtPayeeRules, func(rule domain.DebtPayeeRule) string { return rule.ID }); err != nil {
		return err
	}
	if err := replaceRows(tx, "institutions", ds.Institutions, func(in domain.Institution) string { return in.ID }); err != nil {
		return err
	}
	if err := replaceRows(tx, "audit_log", ds.AuditEntries, func(e auditlog.Entry) string { return e.ID }); err != nil {
		return err
	}

	settingsData, err := json.Marshal(ds.Settings)
	if err != nil {
		return err
	}
	if _, err := tx.Exec("DELETE FROM settings"); err != nil {
		return err
	}
	if _, err := tx.Exec("INSERT INTO settings(id, data) VALUES('app', ?)", string(settingsData)); err != nil {
		return err
	}
	// App/UI key-value state.
	if err := replaceKVTable(tx, "appkv", ds.KV); err != nil {
		return err
	}
	if err := replaceKVTable(tx, "settingskv", ds.SettingsKV); err != nil {
		return err
	}
	if err := replaceTransferReceipts(tx, ds.TransferOperations); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	// A full load replaces the entire dataset, so advance the mutation revision —
	// same reasoning as Wipe (§1.6). Undo/redo, sample-load, and import all funnel
	// through here, and revision-keyed memoization (read-accessor caches, derived
	// views such as the dashboard selectors) must invalidate when the whole dataset
	// is swapped underneath them, otherwise they serve stale rows.
	s.tellUnits()
	s.markMutation()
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
