// SPDX-License-Identifier: MIT

package kernel

import (
	"encoding/json"

	"github.com/monstercameron/CashFlux/internal/auditlog"
	"github.com/monstercameron/CashFlux/internal/customfields"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/rules"
	"github.com/monstercameron/CashFlux/internal/settings"
	"github.com/monstercameron/CashFlux/internal/workflow"
)

// Collection names one kind of record and says how to read a record's id.
type Collection[T any] struct {
	table string
	id    func(T) string
}

// Table returns the storage table the collection lives in.
func (c Collection[T]) Table() string { return c.table }

// ID returns a record's id.
func (c Collection[T]) ID(value T) string { return c.id(value) }

// Every kind of record in the dataset.
var (
	Members          = Collection[domain.Member]{"members", func(v domain.Member) string { return v.ID }}
	Accounts         = Collection[domain.Account]{"accounts", func(v domain.Account) string { return v.ID }}
	AccountGroups    = Collection[domain.AccountGroup]{"accountgroups", func(v domain.AccountGroup) string { return v.ID }}
	Institutions     = Collection[domain.Institution]{"institutions", func(v domain.Institution) string { return v.ID }}
	BalanceSnapshots = Collection[domain.BalanceSnapshot]{"balance_snapshots", func(v domain.BalanceSnapshot) string { return v.ID }}
	Categories       = Collection[domain.Category]{"categories", func(v domain.Category) string { return v.ID }}
	Transactions     = Collection[domain.Transaction]{"transactions", func(v domain.Transaction) string { return v.ID }}
	TxnLinks         = Collection[domain.TxnLink]{"txnlinks", func(v domain.TxnLink) string { return v.ID }}
	PayeeAliases     = Collection[domain.PayeeAlias]{"payeealiases", func(v domain.PayeeAlias) string { return v.ID }}
	Rules            = Collection[rules.Rule]{"rules", func(v rules.Rule) string { return v.ID }}
	Documents        = Collection[domain.Document]{"documents", func(v domain.Document) string { return v.ID }}
	Recurring        = Collection[domain.Recurring]{"recurring", func(v domain.Recurring) string { return v.ID }}
	Cancellations    = Collection[domain.SubscriptionCancellation]{"subcancellations", func(v domain.SubscriptionCancellation) string { return v.ID }}
	Ignores          = Collection[domain.SubscriptionIgnore]{"subignores", func(v domain.SubscriptionIgnore) string { return v.ID }}
	Budgets          = Collection[domain.Budget]{"budgets", func(v domain.Budget) string { return v.ID }}
	Goals            = Collection[domain.Goal]{"goals", func(v domain.Goal) string { return v.ID }}
	Earmarks         = Collection[domain.Earmark]{"earmarks", func(v domain.Earmark) string { return v.ID }}
	AllocProfiles    = Collection[domain.AllocationProfile]{"allocprofiles", func(v domain.AllocationProfile) string { return v.ID }}
	Plans            = Collection[domain.Plan]{"plans", func(v domain.Plan) string { return v.ID }}
	Events           = Collection[domain.Event]{"events", func(v domain.Event) string { return v.ID }}
	SweepRules       = Collection[domain.SweepRule]{"sweeprules", func(v domain.SweepRule) string { return v.ID }}
	DebtPayments     = Collection[domain.DebtPaymentLink]{"debt_payment_links", func(v domain.DebtPaymentLink) string { return v.ID }}
	DebtPayeeRules   = Collection[domain.DebtPayeeRule]{"debt_payee_rules", func(v domain.DebtPayeeRule) string { return v.ID }}
	Holdings         = Collection[domain.Holding]{"holdings", func(v domain.Holding) string { return v.ID }}
	RealizedSales    = Collection[domain.RealizedSale]{"realizedsales", func(v domain.RealizedSale) string { return v.ID }}
	SharedExpenses   = Collection[domain.SharedExpense]{"sharedexpenses", func(v domain.SharedExpense) string { return v.ID }}
	Settlements      = Collection[domain.Settlement]{"settlements", func(v domain.Settlement) string { return v.ID }}
	Tasks            = Collection[domain.Task]{"tasks", func(v domain.Task) string { return v.ID }}
	CustomFields     = Collection[customfields.Def]{"customfielddefs", func(v customfields.Def) string { return v.ID }}
	SavedInsights    = Collection[domain.SavedInsight]{"savedinsights", func(v domain.SavedInsight) string { return v.ID }}
	Conversations    = Collection[domain.Conversation]{"conversations", func(v domain.Conversation) string { return v.ID }}
	Formulas         = Collection[domain.Formula]{"formulas", func(v domain.Formula) string { return v.ID }}
	CustomPages      = Collection[domain.CustomPage]{"custompages", func(v domain.CustomPage) string { return v.ID }}
	Placements       = Collection[domain.Placement]{"placements", func(v domain.Placement) string { return v.Surface + "/" + v.ID }}
	Molecules        = Collection[domain.Molecule]{"molecules", func(v domain.Molecule) string { return v.Name }}
	Artifacts        = Collection[domain.Artifact]{"artifacts", func(v domain.Artifact) string { return v.ID }}
	Workflows        = Collection[workflow.Workflow]{"workflows", func(v workflow.Workflow) string { return v.ID }}
	WorkflowRuns     = Collection[workflow.Run]{"workflowruns", func(v workflow.Run) string { return v.ID }}
)

// rewriters bring a stored record into the form Put gives it, by table. Every collection is here.
var rewriters = map[string]func(raw json.RawMessage) (json.RawMessage, error){
	settingsTable:          rewriter(household),
	Members.table:          rewriter(Members),
	Accounts.table:         rewriter(Accounts),
	AccountGroups.table:    rewriter(AccountGroups),
	Institutions.table:     rewriter(Institutions),
	BalanceSnapshots.table: rewriter(BalanceSnapshots),
	Categories.table:       rewriter(Categories),
	Transactions.table:     rewriter(Transactions),
	TxnLinks.table:         rewriter(TxnLinks),
	PayeeAliases.table:     rewriter(PayeeAliases),
	Rules.table:            rewriter(Rules),
	Documents.table:        rewriter(Documents),
	Recurring.table:        rewriter(Recurring),
	Cancellations.table:    rewriter(Cancellations),
	Ignores.table:          rewriter(Ignores),
	Budgets.table:          rewriter(Budgets),
	Goals.table:            rewriter(Goals),
	Earmarks.table:         rewriter(Earmarks),
	AllocProfiles.table:    rewriter(AllocProfiles),
	Plans.table:            rewriter(Plans),
	Events.table:           rewriter(Events),
	SweepRules.table:       rewriter(SweepRules),
	DebtPayments.table:     rewriter(DebtPayments),
	DebtPayeeRules.table:   rewriter(DebtPayeeRules),
	Holdings.table:         rewriter(Holdings),
	RealizedSales.table:    rewriter(RealizedSales),
	SharedExpenses.table:   rewriter(SharedExpenses),
	Settlements.table:      rewriter(Settlements),
	Tasks.table:            rewriter(Tasks),
	CustomFields.table:     rewriter(CustomFields),
	SavedInsights.table:    rewriter(SavedInsights),
	Conversations.table:    rewriter(Conversations),
	Formulas.table:         rewriter(Formulas),
	CustomPages.table:      rewriter(CustomPages),
	Placements.table:       rewriter(Placements),
	Molecules.table:        rewriter(Molecules),
	Artifacts.table:        rewriter(Artifacts),
	Workflows.table:        rewriter(Workflows),
	WorkflowRuns.table:     rewriter(WorkflowRuns),
}

func rewriter[T any](c Collection[T]) func(json.RawMessage) (json.RawMessage, error) {
	return func(raw json.RawMessage) (json.RawMessage, error) {
		value, err := decode[T](c.table, "", raw)
		if err != nil {
			return nil, err
		}
		return json.Marshal(value)
	}
}

// historyTable is where the history is kept.
const historyTable = "audit_log"

// History is what has been done to the dataset. Commands do not write to it: the kernel adds an
// entry for each of them.
var History = Collection[auditlog.Entry]{historyTable, func(v auditlog.Entry) string { return v.ID }}

// settingsRow is the table and id of the single household settings record.
const (
	settingsTable = "settings"
	settingsID    = "app"
)

var household = Collection[settings.Settings]{settingsTable, func(settings.Settings) string { return settingsID }}

// Settings returns the household settings with defaults applied. The device's AI credential is
// never included.
func Settings(r Reader) (settings.Settings, error) {
	value, _, err := Get(r, household, settingsID)
	if err != nil {
		return settings.Settings{}, err
	}
	if value.BaseCurrency == "" {
		value.BaseCurrency = defaultCurrency
	}
	return value, nil
}

// PutSettings stages the household settings. A credential in the value is ignored.
func PutSettings(tx *Tx, value settings.Settings) error {
	value.OpenAIKey = ""
	return Put(tx, household, value)
}

const defaultCurrency = "USD"

// Keyspace is a table of named text values.
type Keyspace struct{ table string }

// Ref names the record of a named value.
func (s Keyspace) Ref(name string) RecordRef { return RecordRef{s.table, name} }

// The two tables of named values.
var (
	// Values travel with the dataset.
	Values = Keyspace{"appkv"}
	// SettingValues hold configuration that travels with the dataset.
	SettingValues = Keyspace{"settingskv"}
)
