// SPDX-License-Identifier: MIT

package datasetmerge

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/monstercameron/CashFlux/internal/auditlog"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/store"
)

// kind is one kind of record: what a snapshot calls the list of them, and what the kernel calls their table.
type kind struct{ list, table string }

// kinds are all of them. What a snapshot holds beside them are the settings and the state of the app, and those are not joined.
var kinds = []kind{
	{"members", kernel.Members.Table()}, {"accounts", kernel.Accounts.Table()}, {"accountGroups", kernel.AccountGroups.Table()},
	{"institutions", kernel.Institutions.Table()}, {"balanceSnapshots", kernel.BalanceSnapshots.Table()},
	{"categories", kernel.Categories.Table()}, {"transactions", kernel.Transactions.Table()}, {"txnLinks", kernel.TxnLinks.Table()},
	{"payeeAliases", kernel.PayeeAliases.Table()}, {"rules", kernel.Rules.Table()}, {"documents", kernel.Documents.Table()},
	{"recurring", kernel.Recurring.Table()}, {"subscriptionCancellations", kernel.Cancellations.Table()},
	{"subscriptionIgnores", kernel.Ignores.Table()}, {"budgets", kernel.Budgets.Table()}, {"goals", kernel.Goals.Table()},
	{"earmarks", kernel.Earmarks.Table()}, {"allocProfiles", kernel.AllocProfiles.Table()}, {"plans", kernel.Plans.Table()},
	{"events", kernel.Events.Table()}, {"sweepRules", kernel.SweepRules.Table()}, {"debtPaymentLinks", kernel.DebtPayments.Table()},
	{"debtPayeeRules", kernel.DebtPayeeRules.Table()}, {"holdings", kernel.Holdings.Table()}, {"realizedSales", kernel.RealizedSales.Table()},
	{"sharedExpenses", kernel.SharedExpenses.Table()}, {"settlements", kernel.Settlements.Table()}, {"tasks", kernel.Tasks.Table()},
	{"customFieldDefs", kernel.CustomFields.Table()}, {"savedInsights", kernel.SavedInsights.Table()},
	{"conversations", kernel.Conversations.Table()}, {"formulas", kernel.Formulas.Table()}, {"customPages", kernel.CustomPages.Table()},
	{"placements", kernel.Placements.Table()}, {"molecules", kernel.Molecules.Table()}, {"artifacts", kernel.Artifacts.Table()},
	{"workflows", kernel.Workflows.Table()}, {"workflowRuns", kernel.WorkflowRuns.Table()}, {"auditEntries", kernel.History.Table()},
}

// others are the parts of a snapshot that are no records. The receipts of transferOperations only help a device to send the same
// transfer again, and no device of the source ever sends one to the target.
var others = map[string]bool{"schemaVersion": true, "transferOperations": true, "settings": true, "appState": true, "settingsState": true}

// tree is a decoded record. Its numbers are json.Number, so that none of them is rounded.
type tree = map[string]any

// household is one of the two, brought to the version of today.
type household struct {
	ds store.Dataset
	// doc is the snapshot as it was stored.
	doc map[string]json.RawMessage
}

func open(raw []byte) (*household, error) {
	h := new(household)
	if err := json.Unmarshal(raw, &h.doc); err != nil {
		return nil, err
	}
	ds, err := store.Import(raw)
	if err != nil {
		return nil, err
	}
	h.ds = ds
	return h, h.complete()
}

// ErrMore means that a household was saved by a version of the app that keeps more about its records than this one knows.
var ErrMore = errors.New("a household has details that this version of the server does not know; update the server first")

// complete makes sure that nothing in the records is lost by reading them. What earlier versions stored in another form is
// brought to the form of today by store.Import.
func (h *household) complete() error {
	var version int
	if json.Unmarshal(h.doc["schemaVersion"], &version) != nil || version != store.SchemaVersion {
		return nil
	}
	records := make(map[string]json.RawMessage, len(kinds))
	for _, k := range kinds {
		if raw, ok := h.doc[k.list]; ok {
			records[k.list] = raw
		}
	}
	raw, err := json.Marshal(records)
	if err != nil {
		return err
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(new(store.Dataset)); err != nil {
		return fmt.Errorf("%w (%w)", ErrMore, err)
	}
	return nil
}

// unknown returns the parts of the snapshot that this version does not know.
func (h *household) unknown() []string {
	known := make(map[string]bool, len(kinds))
	for _, k := range kinds {
		known[k.list] = true
	}
	var out []string
	for name := range h.doc {
		if !known[name] && !others[name] {
			out = append(out, name)
		}
	}
	return out
}

// document returns the household as a snapshot holds it, part by part.
func (h *household) document() (map[string]json.RawMessage, error) {
	raw, err := store.Export(h.ds)
	if err != nil {
		return nil, err
	}
	out := make(map[string]json.RawMessage)
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, fmt.Errorf("read what was exported: %w", err)
	}
	return out, nil
}

// records returns the records by table.
func (h *household) records() (map[string][]tree, error) {
	doc, err := h.document()
	if err != nil {
		return nil, err
	}
	out := make(map[string][]tree, len(kinds))
	for _, k := range kinds {
		var list []tree
		if raw, ok := doc[k.list]; ok {
			if err := decode(raw, &list); err != nil {
				return nil, fmt.Errorf("read %s: %w", k.list, err)
			}
		}
		out[k.table] = list
	}
	return out, nil
}

// idField is where a kind of record keeps its id.
func idField(table string) string {
	switch table {
	case kernel.Molecules.Table():
		return "name"
	case kernel.Rules.Table(), kernel.History.Table():
		return "ID"
	}
	return "id"
}

// idOf returns the id of a record as the kernel knows it. A tile has the surface that it is on in front.
func idOf(table string, record tree) string {
	id := text(record, idField(table))
	if table == kernel.Placements.Table() {
		return text(record, "surface") + "/" + id
	}
	return id
}

func text(record tree, field string) string {
	value, _ := record[field].(string)
	return value
}

func decode(raw []byte, into any) error {
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	return decoder.Decode(into)
}

// as turns one form of a record into another one: a tree into its type, or the other way round.
func as[T any](from any) (T, error) {
	var out T
	raw, err := json.Marshal(from)
	if err == nil {
		err = decode(raw, &out)
	}
	return out, err
}

// clone returns a copy that shares nothing with the original.
func clone[T any](value T) T {
	var copied func(any) any
	copied = func(value any) any {
		switch v := value.(type) {
		case map[string]any:
			out := make(map[string]any, len(v))
			for name, each := range v {
				out[name] = copied(each)
			}
			return out
		case []any:
			out := make([]any, len(v))
			for i, each := range v {
				out[i] = copied(each)
			}
			return out
		}
		return value
	}
	return copied(value).(T)
}

// contents is what two records with the same contents have in common, however they were written.
func contents(value any) string {
	raw, err := json.Marshal(value)
	if err != nil {
		return "" // never: it was read from JSON
	}
	return string(raw)
}

// withoutValues returns an entry of the history as it is kept once it is too old for an Undo.
func withoutValues(entry tree) (auditlog.Entry, error) {
	e, err := as[auditlog.Entry](entry)
	return e.WithoutValues(), err
}

// progress is how far the app got with something that goes on. Two copies of a household differ in it as soon as one of them
// was open on a day when a bill was due. The bill is the same one all the same, and whoever took it for two would pay it
// twice from then on. The one that got further is right, because what it booked comes along.
var progress = map[string][]string{
	kernel.Recurring.Table():  {"nextDue"},
	kernel.Workflows.Table():  {"trigger", "nextRun"},
	kernel.SweepRules.Table(): {"lastProposed"},
	kernel.Budgets.Table():    {"recurringCover", "lastAppliedPeriod"},
}

// essence is the contents of a record without its progress, and without the mark by which a goal knows its purchases again: that
// follows from the purchases, and a copy from before it was kept has none.
func essence(table string, record tree) string {
	if spent, ok := record["spent"].([]any); ok && table == kernel.Goals.Table() && len(spent) > 0 {
		record = clone(record)
		for _, entry := range record["spent"].([]any) {
			delete(asTree(entry), "basis")
		}
		return contents(record)
	}
	path := progress[table]
	if path == nil {
		return contents(record)
	}
	record = clone(record)
	if at := within(record, path); at != nil {
		delete(at, path[len(path)-1])
	}
	return contents(record)
}

// within returns the object that has the last field of a path, or nil.
func within(record tree, path []string) tree {
	for _, field := range path[:len(path)-1] {
		record, _ = record[field].(tree)
	}
	return record
}

// goOn takes over the progress of the same record in the source when that got further.
func goOn(table string, mine, theirs tree) {
	path := progress[table]
	if path == nil {
		return
	}
	last := path[len(path)-1]
	own, other := within(mine, path), within(theirs, path)
	if own == nil || other == nil || !later(text(other, last), text(own, last)) {
		return
	}
	own[last] = other[last]
}

// later compares two days or times as they are stored.
func later(a, b string) bool {
	at, errA := time.Parse(time.RFC3339, a)
	bt, errB := time.Parse(time.RFC3339, b)
	if errA != nil || errB != nil {
		return a > b // days, or nothing yet
	}
	return at.After(bt)
}
