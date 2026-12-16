// SPDX-License-Identifier: MIT

// Package store persists CashFlux data. This file defines the pure, platform-
// independent core: the Dataset aggregate, Settings, and schema-versioned JSON
// export/import (with migration). The IndexedDB-backed implementation lives in a
// separate, syscall/js file; this core unit-tests on native Go.
package store

import (
	"encoding/json"
	"fmt"
	"time"

	"github.com/monstercameron/CashFlux/internal/aispend"
	"github.com/monstercameron/CashFlux/internal/auditlog"
	"github.com/monstercameron/CashFlux/internal/customfields"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/rules"
	"github.com/monstercameron/CashFlux/internal/workflow"
)

// PayoffBaseline snapshots the total debt owed when the user started tracking
// payoff progress, so "paid off $X since you started" can be measured against it.
type PayoffBaseline struct {
	TotalOwed int64     `json:"totalOwed"` // minor units, base currency
	Currency  string    `json:"currency"`
	StartedAt time.Time `json:"startedAt"`
}

// SchemaVersion is the current on-disk dataset schema version. Bump it when the
// shape changes and add a migration step in migrate.
const SchemaVersion = 2

// Settings holds app-wide configuration persisted alongside the data.
type Settings struct {
	// DefaultAccountID is the household fallback account for new transactions.
	// Missing or archived accounts are ignored at resolution time and the saved
	// value is never rewritten as a side effect.
	DefaultAccountID      string               `json:"defaultAccountId,omitempty"`
	BaseCurrency          string               `json:"baseCurrency"`
	FXRates               map[string]float64   `json:"fxRates,omitempty"`
	FXUpdatedAt           map[string]time.Time `json:"fxUpdatedAt,omitempty"` // when each FX rate was last set (L4 staleness)
	OpenAIKey             string               `json:"openAiKey,omitempty"`
	OpenAIModel           string               `json:"openAiModel,omitempty"`
	OpenAIReasoningEffort string               `json:"openAiReasoningEffort,omitempty"` // "low"|"medium"|"high"; thinking level for reasoning models
	OpenAIBaseURL         string               `json:"openAiBaseUrl,omitempty"`         // AG18: OpenAI-compatible base URL override (Ollama/LM Studio/proxy); empty = api.openai.com
	FreshnessOverrides    map[string]int       `json:"freshnessOverrides,omitempty"`
	BudgetMethodology     string               `json:"budgetMethodology,omitempty"` // budgeting.Methodology; empty = simple
	FlexBudget            int64                `json:"flexBudget,omitempty"`        // BG2: the single flex-budgeting number (minor units, base currency); 0 = unset
	PayoffBaseline        *PayoffBaseline      `json:"payoffBaseline,omitempty"`    // debt-payoff progress baseline (L5)
	Music                 *MusicState          `json:"music,omitempty"`             // background-music resume point (checkpointed)
	// AISpend is the running record of what the AI features have cost, split by
	// month and by the feature that spent it (EC-15). Additive and absent on
	// datasets saved before the meter existed; trimmed to a rolling year so it
	// stays small enough to ride along with everything else.
	AISpend []aispend.Bucket `json:"aiSpend,omitempty"`
	// AISpendCapUSD is the household's own monthly ceiling on AI spend, in
	// dollars. Zero means no cap — the meter still counts, it just has nothing to
	// warn against.
	AISpendCapUSD float64 `json:"aiSpendCapUsd,omitempty"`
}

// MusicState is the background music's durable resume point: the on/off choice,
// volume, and the current track index + position. Checkpointed into the dataset
// (not streamed) so it travels with export/import and backups and resumes on a
// fresh device. The live, high-frequency position lives in localStorage.
type MusicState struct {
	Enabled  bool    `json:"enabled"`
	Volume   float64 `json:"volume"`
	Index    int     `json:"index"`
	Position float64 `json:"position"`
}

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

// AuditLogCap is the maximum number of audit entries persisted to the dataset.
// Older entries are dropped when the cap is exceeded so the JSON blob does not
// grow unbounded across many sessions.
const AuditLogCap = 200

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
	var ds Dataset
	if err := json.Unmarshal(data, &ds); err != nil {
		return Dataset{}, fmt.Errorf("store: import: %w", err)
	}
	migrated, err := migrate(ds)
	if err != nil {
		return Dataset{}, err
	}
	return migrated, nil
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

// ReplayExport loads the prepared dataset into a scratch store, replays records
// in order and exports the result. It produces the same bytes as Export after
// Load(Import(data)), ReplayChanges and Snapshot on a fresh store, without
// decoding data a second time. Load may share the prepared slices, so the
// prepared dataset is consumed: it cannot be loaded or replayed again.
func (p *PreparedDataset) ReplayExport(records []RecordChange) ([]byte, error) {
	if p == nil || !p.valid {
		return nil, fmt.Errorf("store: dataset has not been prepared")
	}
	ds := p.dataset
	p.dataset, p.valid = Dataset{}, false
	st, err := NewMemory()
	if err != nil {
		return nil, err
	}
	defer st.Close()
	if err := st.Load(ds); err != nil {
		return nil, err
	}
	if err := st.ReplayChanges(records); err != nil {
		return nil, err
	}
	replayed, err := st.Snapshot()
	if err != nil {
		return nil, err
	}
	return Export(replayed)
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
	if ds.SchemaVersion == 0 {
		ds.SchemaVersion = 1
	}
	if ds.SchemaVersion > SchemaVersion {
		return Dataset{}, fmt.Errorf("store: dataset schema version %d is newer than supported version %d", ds.SchemaVersion, SchemaVersion)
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
	ds = backfillLegacyTransferGroups(ds)
	return backfillBudgetCurrencies(ds), nil
}
