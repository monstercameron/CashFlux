// SPDX-License-Identifier: MIT

// Package store persists CashFlux data. This file defines the pure, platform-
// independent core: the Dataset aggregate, Settings, and schema-versioned JSON
// export/import (with migration). The IndexedDB-backed implementation lives in a
// separate, syscall/js file; this core unit-tests on native Go.
package store

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/monstercameron/CashFlux/internal/auditlog"
	"github.com/monstercameron/CashFlux/internal/categorytree"
	"github.com/monstercameron/CashFlux/internal/customfields"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/jsondepth"
	"github.com/monstercameron/CashFlux/internal/rules"
	"github.com/monstercameron/CashFlux/internal/settings"
	"github.com/monstercameron/CashFlux/internal/workflow"
)

// SchemaVersion is the current on-disk dataset schema version. Bump it when the
// shape changes and add a migration step in migrate.
//
// Version 3 is what the new app saves, and testdata/format.txt says what is new in it. An app that reads
// version 2 would open such a household without a word and drop what it does not know with the next
// save. From 3 on it refuses the household and keeps a copy.
const SchemaVersion = 3

// unitsVersion is the first version that keeps the amounts of every currency with its own decimals, or
// says in Settings.TwoDecimals that it does not. It never changes.
const unitsVersion = 3

// ErrRecoveryCopy means that this is a household as it lay on the device, and not an export.
var ErrRecoveryCopy = errors.New("store: a copy for recovery and not an export")

// PayoffBaseline, Settings and MusicState are defined in package settings so that code above the
// store can use them without depending on SQLite. These names remain for the store's callers.
type (
	PayoffBaseline = settings.PayoffBaseline
	Settings       = settings.Settings
	MusicState     = settings.MusicState
)

// Dataset is the complete CashFlux dataset: every entity plus settings. It is
// the unit of export, import, and (later) sync.
type Dataset struct {
	// TransferOperations keeps durable transfer retries idempotent after hydration.
	TransferOperations        []TransferOperationReceipt        `json:"transferOperations,omitempty"`
	SchemaVersion             int                               `json:"schemaVersion"`
	Members                   []domain.Member                   `json:"members"`
	Accounts                  []domain.Account                  `json:"accounts"`
	Categories                []domain.Category                 `json:"categories"`
	Transactions              []domain.Transaction              `json:"transactions"`
	Budgets                   []domain.Budget                   `json:"budgets"`
	Goals                     []domain.Goal                     `json:"goals"`
	Holdings                  []domain.Holding                  `json:"holdings,omitempty"`
	RealizedSales             []domain.RealizedSale             `json:"realizedSales,omitempty"`
	BalanceSnapshots          []domain.BalanceSnapshot          `json:"balanceSnapshots,omitempty"`
	Tasks                     []domain.Task                     `json:"tasks"`
	CustomFields              []customfields.Def                `json:"customFieldDefs,omitempty"`
	Rules                     []rules.Rule                      `json:"rules,omitempty"`
	Documents                 []domain.Document                 `json:"documents,omitempty"`
	SavedInsights             []domain.SavedInsight             `json:"savedInsights,omitempty"`
	Conversations             []domain.Conversation             `json:"conversations,omitempty"`
	Recurring                 []domain.Recurring                `json:"recurring,omitempty"`
	AllocProfiles             []domain.AllocationProfile        `json:"allocProfiles,omitempty"`
	Formulas                  []domain.Formula                  `json:"formulas,omitempty"`
	Plans                     []domain.Plan                     `json:"plans,omitempty"`
	CustomPages               []domain.CustomPage               `json:"customPages,omitempty"`
	Placements                []domain.Placement                `json:"placements,omitempty"`
	Molecules                 []domain.Molecule                 `json:"molecules,omitempty"`
	Artifacts                 []domain.Artifact                 `json:"artifacts,omitempty"`
	Workflows                 []workflow.Workflow               `json:"workflows,omitempty"`
	WorkflowRuns              []workflow.Run                    `json:"workflowRuns,omitempty"`
	SharedExpenses            []domain.SharedExpense            `json:"sharedExpenses,omitempty"`
	Settlements               []domain.Settlement               `json:"settlements,omitempty"`
	Earmarks                  []domain.Earmark                  `json:"earmarks,omitempty"`
	TxnLinks                  []domain.TxnLink                  `json:"txnLinks,omitempty"`
	Events                    []domain.Event                    `json:"events,omitempty"`
	AccountGroups             []domain.AccountGroup             `json:"accountGroups,omitempty"`
	SweepRules                []domain.SweepRule                `json:"sweepRules,omitempty"`
	Institutions              []domain.Institution              `json:"institutions,omitempty"`
	PayeeAliases              []domain.PayeeAlias               `json:"payeeAliases,omitempty"`
	SubscriptionIgnores       []domain.SubscriptionIgnore       `json:"subscriptionIgnores,omitempty"`
	SubscriptionCancellations []domain.SubscriptionCancellation `json:"subscriptionCancellations,omitempty"`
	DebtPaymentLinks          []domain.DebtPaymentLink          `json:"debtPaymentLinks,omitempty"`
	DebtPayeeRules            []domain.DebtPayeeRule            `json:"debtPayeeRules,omitempty"`
	AuditEntries              []auditlog.Entry                  `json:"auditEntries,omitempty"`
	// KV is app/UI state ported off scattered localStorage into the SQLite dataset:
	// dashboard layout, widget config, view filters, the activity feed, etc. Keeping
	// it here makes the dataset the single source of truth and a wipe clears it too.
	KV map[string]string `json:"appState,omitempty"`
	// SettingsKV is config/preferences ported off localStorage (theme, fonts,
	// language, prefs, muzak, rail, …). Unlike KV it is PRESERVED by a wipe — it's
	// settings, not financial data.
	SettingsKV map[string]string `json:"settingsState,omitempty"`
	Settings   Settings          `json:"settings"`
}

// Export serializes the dataset to indented JSON, stamping the current schema
// version.
func Export(ds Dataset) ([]byte, error) {
	ds.SchemaVersion = SchemaVersion
	ds.TransferOperations = liveTransferReceipts(ds.TransferOperations, ds.Transactions)
	b, err := json.MarshalIndent(ds, "", "  ")
	if err != nil {
		return nil, fmt.Errorf("store: export: %w", err)
	}
	return b, nil
}

// Import parses a dataset from JSON and migrates it to the current schema.
func Import(data []byte) (Dataset, error) {
	data = bytes.TrimPrefix(data, []byte{0xef, 0xbb, 0xbf})
	var ds Dataset
	if jsondepth.Exceeds(data) {
		return Dataset{}, errors.New("store: import: nested too deep")
	}
	if err := json.Unmarshal(data, &ds); err != nil {
		if Newer(data) {
			err = errors.Join(ErrNewer, err)
		}
		return Dataset{}, fmt.Errorf("store: import: %w", err)
	}
	if len(ds.Members)+len(ds.Accounts)+len(ds.Transactions) == 0 && recoveryCopy(data) {
		return Dataset{}, fmt.Errorf("store: import: %w", ErrRecoveryCopy)
	}
	ds.Settings.TwoDecimals = ds.Settings.TwoDecimals.With() // no others than those it can be
	if ds.SchemaVersion < unitsVersion {
		ds.Settings.TwoDecimals = OnceTwoIn(data)
	}
	migrated, err := migrate(ds)
	if err != nil {
		return Dataset{}, err
	}
	return migrated, nil
}

// recoveryCopy reports whether data wraps a dataset as it is kept on a device. That would read as a
// household with nothing in it. Its number does not tell them apart: it is one ahead of the app that
// wrote it, and so the same as that of a dataset of the next one.
func recoveryCopy(data []byte) bool {
	var header struct {
		Checkpoint int    `json:"cashfluxRecordCheckpoint"`
		Recovery   string `json:"cashfluxRecordRecovery"`
		Copies     string `json:"cashfluxRecoveryCopies"`
	}
	return json.Unmarshal(data, &header) == nil && (header.Checkpoint != 0 || header.Recovery != "" || header.Copies != "")
}

// PreparedDataset is a dataset that passed Import's complete validation and
// migration pipeline. Its contents are private so callers cannot invalidate
// that guarantee between preparation and persistence.
type PreparedDataset struct {
	dataset Dataset
	valid   bool
}

// PrepareDataset parses, validates, and migrates import JSON for a later
// SQLiteStore.LoadPrepared call. Use Load for datasets not produced here.
func PrepareDataset(data []byte) (*PreparedDataset, error) {
	ds, err := Import(data)
	if err != nil {
		return nil, err
	}
	return &PreparedDataset{dataset: ds, valid: true}, nil
}

// Counts returns aggregate entity counts for non-sensitive logging.
func (p *PreparedDataset) Counts() (accounts, transactions int) {
	if p == nil || !p.valid {
		return 0, 0
	}
	return len(p.dataset.Accounts), len(p.dataset.Transactions)
}

// migrate brings a decoded dataset up to the current schema version. Unversioned
// data (version 0) is treated as the initial release. Newer-than-supported data
// is rejected rather than silently mishandled.
func migrate(ds Dataset) (Dataset, error) {
	if ds.SchemaVersion < 0 {
		return Dataset{}, fmt.Errorf("store: invalid schema version %d", ds.SchemaVersion)
	}
	if ds.SchemaVersion == 0 {
		ds.SchemaVersion = 1
	}
	if ds.SchemaVersion > SchemaVersion {
		return Dataset{}, fmt.Errorf("%w: dataset schema version %d is newer than supported version %d", ErrNewer, ds.SchemaVersion, SchemaVersion)
	}
	if ds.SchemaVersion < 2 {
		ds = migrateLegacyRuleSemantics(ds)
	}
	ds.SchemaVersion = SchemaVersion
	ds.TransferOperations = liveTransferReceipts(ds.TransferOperations, ds.Transactions)
	ds, err := backfillLiabilitySigns(ds)
	if err != nil {
		return Dataset{}, err
	}
	ds, _ = MendMoneyBack(backfillLegacyTransferGroups(ds))
	ds = migrateLegacyBalanceAdjustments(ds)
	ds.Categories, _ = categorytree.BreakCycles(ds.Categories)
	return nameRecurring(mendBudgetStarts(nameCurrencies(ds))), nil
}
