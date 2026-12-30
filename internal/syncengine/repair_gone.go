// SPDX-License-Identifier: MIT

package syncengine

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/monstercameron/CashFlux/internal/auditlog"
	"github.com/monstercameron/CashFlux/internal/bills"
	"github.com/monstercameron/CashFlux/internal/categoryids"
	"github.com/monstercameron/CashFlux/internal/domain"
	goalmath "github.com/monstercameron/CashFlux/internal/goals"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/accounts"
	"github.com/monstercameron/CashFlux/internal/kernel/artifacts"
	"github.com/monstercameron/CashFlux/internal/kernel/budgets"
	"github.com/monstercameron/CashFlux/internal/kernel/categories"
	"github.com/monstercameron/CashFlux/internal/kernel/events"
	"github.com/monstercameron/CashFlux/internal/kernel/goals"
	people "github.com/monstercameron/CashFlux/internal/kernel/household"
	"github.com/monstercameron/CashFlux/internal/kernel/recurring"
	"github.com/monstercameron/CashFlux/internal/kernel/tasks"
	"github.com/monstercameron/CashFlux/internal/kernel/transactions"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/store"
	"github.com/monstercameron/CashFlux/internal/workflow"
)

// This file keeps names from leading nowhere. One device removes a record while the other, which has not
// heard of it, adds something that names it: a goal for a person who was removed, a budget for a category
// that was merged. Neither command could see the other. After the two are put together, the household is as
// if the removal had come last: what the removing command does to everything that names a record is done
// once more, by the same code of the kernel.

const (
	categoryTable     = "categories"
	recurringTable    = "recurring"
	categoryMergesKey = kernel.MergesKey
	learnedKey        = "cashflux:learn-tally"
)

// mayNeedRepair reports whether something that arrived can leave records that no longer fit together.
func mayNeedRepair(c store.RecordChange) bool {
	switch c.Table {
	case auditLogTable:
		return false
	case valueTable, settingValueTable:
		return kernel.NamesRecords(c.Table, c.ID) || c.ID == categoryMergesKey || c.ID == learnedKey || isPreferences(c)
	}
	return true
}

// goneRecord is a record that a command removed.
type goneRecord struct {
	key  RecordKey
	at   time.Time
	name string
	// record is what it was, or nil when nobody knows any more.
	record json.RawMessage
}

// forgetting takes records of one table out of everything that names them, in the order of the list: what
// passes to somebody else comes before what is only taken out.
var forgetting = []struct {
	table  string
	forget func(tx *kernel.Tx, gone []goneRecord, merges map[string]string) error
}{
	{kernel.Members.Table(), each(func(tx *kernel.Tx, g goneRecord) error {
		heir, err := kernel.Successor(tx, kernel.Members.Table(), g.key.ID)
		if err != nil {
			return err
		}
		return people.Forget(tx, g.key.ID, heir, g.name)
	})},
	{kernel.Categories.Table(), func(tx *kernel.Tx, gone []goneRecord, merges map[string]string) error {
		return forgetCategories(tx, gone, merges, nil)
	}},
	{kernel.Institutions.Table(), each(func(tx *kernel.Tx, g goneRecord) error {
		return accounts.ForgetInstitution(tx, g.key.ID, g.name)
	})},
	{kernel.Accounts.Table(), each(func(tx *kernel.Tx, g goneRecord) error { return accounts.Forget(tx, g.key.ID) })},
	{kernel.Goals.Table(), each(func(tx *kernel.Tx, g goneRecord) error { return goals.Forget(tx, g.key.ID) })},
	{kernel.Budgets.Table(), each(func(tx *kernel.Tx, g goneRecord) error { return budgets.Forget(tx, g.key.ID) })},
	{kernel.Events.Table(), each(func(tx *kernel.Tx, g goneRecord) error { return events.Forget(tx, g.key.ID) })},
	{kernel.Recurring.Table(), each(forgetBill)},
	{kernel.Transactions.Table(), func(tx *kernel.Tx, gone []goneRecord, _ map[string]string) error {
		ids, links := map[string]bool{}, map[tasks.Link]bool{}
		for _, g := range gone {
			ids[g.key.ID], links[tasks.Link{Kind: tasks.ToTransaction, ID: g.key.ID}] = true, true
		}
		if err := recurring.ForgetPayments(tx, ids); err != nil {
			return err
		}
		if err := transactions.Forget(tx, ids); err != nil {
			return err
		}
		if _, err := people.ForgetPayments(tx, ids); err != nil {
			return err
		}
		return tasks.Forget(tx, links)
	}},
	{kernel.Artifacts.Table(), each(func(tx *kernel.Tx, g goneRecord) error { return artifacts.Forget(tx, g.key.ID) })},
	{kernel.Tasks.Table(), func(tx *kernel.Tx, gone []goneRecord, _ map[string]string) error {
		ids := map[string]bool{}
		for _, g := range gone {
			ids[g.key.ID] = true
		}
		return tasks.ForgetParents(tx, ids)
	}},
}

func each(forget func(*kernel.Tx, goneRecord) error) func(*kernel.Tx, []goneRecord, map[string]string) error {
	return func(tx *kernel.Tx, gone []goneRecord, _ map[string]string) error {
		for _, g := range gone {
			if err := forget(tx, g); err != nil {
				return err
			}
		}
		return nil
	}
}

func canBeNamed(table string) bool {
	return slices.IndexFunc(forgetting, func(f struct {
		table  string
		forget func(*kernel.Tx, []goneRecord, map[string]string) error
	}) bool {
		return f.table == table
	}) >= 0
}

func forgetCategories(tx *kernel.Tx, gone []goneRecord, merges, goneParent map[string]string) error {
	for _, g := range gone {
		into, err := mergedInto(tx, g.key.ID, merges)
		if err != nil {
			return err
		}
		var was domain.Category
		if g.record != nil && json.Unmarshal(g.record, &was) != nil {
			was = domain.Category{}
		}
		parent, err := liveParentOf(tx, was.ParentID, goneParent)
		if err != nil {
			return err
		}
		if err := categories.ForgetNamed(tx, g.key.ID, into, parent, cmp.Or(was.Name, g.name)); err != nil {
			return err
		}
	}
	return nil
}

// goneCategoryParents decodes ParentID for every deleted category in gone.
func goneCategoryParents(gone map[RecordKey]goneRecord) map[string]string {
	catTable := kernel.Categories.Table()
	out := map[string]string{}
	for key, g := range gone {
		if key.Table != catTable || len(g.record) == 0 {
			continue
		}
		var was domain.Category
		if json.Unmarshal(g.record, &was) == nil && was.ParentID != "" {
			out[key.ID] = was.ParentID
		}
	}
	return out
}

// liveParentOf follows parent upward past deleted categories in goneParent until it reaches a live
// category or "". It guards against cycles in conflicting or damaged parent links.
func liveParentOf(tx *kernel.Tx, parent string, goneParent map[string]string) (string, error) {
	seen := map[string]bool{}
	for parent != "" && !seen[parent] {
		seen[parent] = true
		if _, here, err := kernel.Get(tx, kernel.Categories, parent); err != nil || here {
			return parent, err
		}
		parent = goneParent[parent]
	}
	return "", nil
}

// mergedInto follows the merges of a category to one that is still there, or to "" when it was removed.
func mergedInto(r kernel.Reader, id string, merges map[string]string) (string, error) {
	seen := map[string]bool{"": true, id: true}
	for next := merges[id]; !seen[next]; next = merges[next] {
		if _, here, err := kernel.Get(r, kernel.Categories, next); err != nil || here {
			return next, err
		}
		seen[next] = true
	}
	return "", nil
}

// goneFrom returns the records that history or the given removals took out of ds, by their key. A record
// that is there again, such as after an undo, is not among them. One that is only marked as removed is.
func goneFrom(ds *store.Dataset, removals []store.RecordChange) map[RecordKey]goneRecord {
	out := map[RecordKey]goneRecord{}
	for _, c := range removals {
		if c.After != nil || !canBeNamed(c.Table) {
			continue
		}
		key := RecordKey{Table: c.Table, ID: c.ID}
		out[key] = goneRecord{key: key, name: nameOfRecord(c), record: c.Before}
	}
	for _, e := range ds.AuditEntries {
		if e.Whole {
			continue
		}
		for _, c := range e.Changes {
			if !c.Removed() || !canBeNamed(c.Table) {
				continue
			}
			key := RecordKey{Table: c.Table, ID: c.ID}
			g := out[key]
			g.key, g.name = key, cmp.Or(g.name, c.Name)
			if g.record == nil {
				g.record = c.Record
			}
			if e.At.After(g.at) {
				g.at = e.At
			}
			out[key] = g
		}
	}
	for key := range idsOf(ds) {
		delete(out, key)
	}
	maps.Copy(out, hiddenIn(ds))
	return out
}

func nameOfRecord(c store.RecordChange) string {
	if c.Before == nil {
		return ""
	}
	if described := kernel.Describe([]kernel.Change{{Table: c.Table, ID: c.ID, Before: c.Before}}); len(described) > 0 {
		return described[0].Name
	}
	return ""
}

// idsOf returns the records of ds that others can name, without those that are marked as removed.
func idsOf(ds *store.Dataset) map[RecordKey]bool {
	out := map[RecordKey]bool{}
	here := func(table, id string) { out[RecordKey{Table: table, ID: id}] = true }
	for i := range ds.Members {
		here(kernel.Members.Table(), ds.Members[i].ID)
	}
	for i := range ds.Categories {
		here(kernel.Categories.Table(), ds.Categories[i].ID)
	}
	for i := range ds.Institutions {
		here(kernel.Institutions.Table(), ds.Institutions[i].ID)
	}
	for i := range ds.Accounts {
		here(kernel.Accounts.Table(), ds.Accounts[i].ID)
	}
	for i := range ds.Goals {
		here(kernel.Goals.Table(), ds.Goals[i].ID)
	}
	for i := range ds.Budgets {
		if ds.Budgets[i].EndedOn.IsZero() {
			here(kernel.Budgets.Table(), ds.Budgets[i].ID)
		}
	}
	for i := range ds.Events {
		here(kernel.Events.Table(), ds.Events[i].ID)
	}
	for i := range ds.Recurring {
		if ds.Recurring[i].RemovedOn.IsZero() {
			here(kernel.Recurring.Table(), ds.Recurring[i].ID)
		}
	}
	for i := range ds.Transactions {
		here(kernel.Transactions.Table(), ds.Transactions[i].ID)
	}
	for i := range ds.Artifacts {
		here(kernel.Artifacts.Table(), ds.Artifacts[i].ID)
	}
	for i := range ds.Tasks {
		here(kernel.Tasks.Table(), ds.Tasks[i].ID)
	}
	return out
}

// removedBetween are the records that one of the copies has and the merged household has not.
func removedBetween(copies []store.Dataset, merged *store.Dataset) []store.RecordChange {
	here := idsOf(merged)
	var out []store.RecordChange
	for i := range copies {
		for _, t := range copies[i].Transactions {
			key := RecordKey{Table: transactionTable, ID: t.ID}
			if !here[key] {
				here[key] = true
				out = append(out, store.RecordChange{Table: key.Table, ID: key.ID, Before: encoded(t)})
			}
		}
		for key := range idsOf(&copies[i]) {
			if here[key] {
				continue
			}
			here[key] = true
			out = append(out, store.RecordChange{Table: key.Table, ID: key.ID, Before: recordOf(&copies[i], key)})
		}
	}
	return out
}

// recordOf encodes the records whose name or place matters after they are gone.
func recordOf(ds *store.Dataset, key RecordKey) json.RawMessage {
	var value any
	switch key.Table {
	case kernel.Members.Table():
		value = ds.Members[slices.IndexFunc(ds.Members, func(v domain.Member) bool { return v.ID == key.ID })]
	case kernel.Categories.Table():
		value = ds.Categories[slices.IndexFunc(ds.Categories, func(v domain.Category) bool { return v.ID == key.ID })]
	case kernel.Institutions.Table():
		value = ds.Institutions[slices.IndexFunc(ds.Institutions, func(v domain.Institution) bool { return v.ID == key.ID })]
	case kernel.Recurring.Table():
		value = ds.Recurring[slices.IndexFunc(ds.Recurring, func(v domain.Recurring) bool { return v.ID == key.ID })]
	default:
		return nil
	}
	return encoded(value)
}

func encoded(value any) json.RawMessage {
	raw, err := json.Marshal(value)
	if err != nil {
		return nil
	}
	return raw
}

// namedIn calls found with every text of a record, also those in JSON that is stored as text, the parts of
// lists that are joined with commas and what follows the last colon, as in the names of values.
func namedIn(raw []byte, found func(string)) {
	start, colon := 0, -1
	for i, c := range raw {
		switch c {
		case ':':
			colon = i
		case '"', '\\', ',':
			if i > start {
				found(string(raw[start:i]))
				if colon >= start && colon+1 < i {
					found(string(raw[colon+1 : i]))
				}
			}
			start = i + 1
		}
	}
}

// goneCategoryNames maps lowercased prior names of gone categories to their keys.
func goneCategoryNames(gone map[RecordKey]goneRecord) map[string][]RecordKey {
	catTable := kernel.Categories.Table()
	out := map[string][]RecordKey{}
	for key, g := range gone {
		if key.Table != catTable {
			continue
		}
		var was domain.Category
		if g.record != nil {
			_ = json.Unmarshal(g.record, &was)
		}
		if name := cmp.Or(was.Name, g.name); name != "" {
			lower := strings.ToLower(name)
			out[lower] = append(out[lower], key)
		}
	}
	return out
}

// markJSONCatNames invokes mark with category names/ids referenced in workflow conditions or
// Placement/CustomPage cat: filters encoded in raw JSON.
func markJSONCatNames(table string, raw []byte, mark func(string)) {
	switch table {
	case kernel.Workflows.Table():
		var wf workflow.Workflow
		if json.Unmarshal(raw, &wf) == nil {
			for _, name := range workflow.ConditionNames(wf.Condition, "txn_category") {
				mark(name)
			}
		}
	case kernel.Placements.Table(), kernel.CustomPages.Table():
		_, _ = categoryids.In(raw, func(idOrName string) string {
			mark(idOrName)
			return idOrName
		})
	}
}

// stillNamed returns the records of gone that something in ds names. It looks at everything a command of the
// kernel could put in order, and leaves out what tells of the past: history, finished runs of workflows and
// what was said to the assistant.
func stillNamed(ds *store.Dataset, gone map[RecordKey]goneRecord) (map[RecordKey]goneRecord, error) {
	if len(gone) == 0 {
		return nil, nil
	}
	byID := make(map[string][]RecordKey, len(gone))
	for key := range gone {
		byID[key.ID] = append(byID[key.ID], key)
	}
	byCatName := goneCategoryNames(gone)
	out := map[RecordKey]goneRecord{}
	found := func(id string) {
		for _, key := range byID[id] {
			out[key] = gone[key]
		}
	}
	foundCatName := func(name string) {
		for _, key := range byCatName[strings.ToLower(name)] {
			out[key] = gone[key]
		}
	}
	for i := range ds.Transactions {
		t := &ds.Transactions[i]
		for _, id := range []string{t.AccountID, t.TransferAccountID, t.BillAccountID, t.CategoryID, t.GoalID, t.MemberID} {
			found(id)
		}
		for _, id := range t.MemberIDs {
			found(id)
		}
		for _, split := range t.Splits {
			found(split.CategoryID)
			found(split.MemberID)
		}
		for _, file := range t.Attachments {
			found(file.ArtifactID)
		}
	}
	rest := *ds
	rest.Transactions, rest.AuditEntries, rest.TransferOperations = nil, nil, nil
	rest.WorkflowRuns, rest.Conversations, rest.SavedInsights = nil, nil, nil
	rest.KV, rest.SettingsKV = maps.Clone(ds.KV), maps.Clone(ds.SettingsKV)
	maps.DeleteFunc(rest.KV, func(key, _ string) bool { return tellsOfThePast(key) || kernel.KeepsNames(valueTable, key) })
	maps.DeleteFunc(rest.SettingsKV, func(key, _ string) bool { return kernel.KeepsNames(settingValueTable, key) })
	rest.Placements = slices.DeleteFunc(slices.Clone(ds.Placements), func(p domain.Placement) bool {
		return !kernel.InHistory(kernel.Placements.Table(), p.Surface+"/"+p.ID)
	})
	raw, err := json.Marshal(rest)
	if err != nil {
		return nil, fmt.Errorf("syncengine: look for records that are gone: %w", err)
	}
	namedIn(raw, found)
	if len(byCatName) > 0 {
		for i := range ds.Workflows {
			for _, name := range workflow.ConditionNames(ds.Workflows[i].Condition, "txn_category") {
				foundCatName(name)
			}
		}
		markFilterNames := func(v any) {
			b, err := json.Marshal(v)
			if err != nil {
				return
			}
			_, _ = categoryids.In(b, func(idOrName string) string {
				foundCatName(idOrName)
				return idOrName
			})
		}
		for i := range rest.Placements {
			markFilterNames(rest.Placements[i])
		}
		for i := range rest.CustomPages {
			markFilterNames(rest.CustomPages[i])
		}
	}
	return out, nil
}

// tellsOfThePast reports whether a value keeps the ids of records that are gone on purpose.
func tellsOfThePast(key string) bool {
	return key == categoryMergesKey || slices.ContainsFunc([]string{
		people.NameKey(""), "cashflux:gone:", "cashflux:import", "cashflux:notif", "cashflux:notify:", "workflow-",
	}, func(prefix string) bool { return strings.HasPrefix(key, prefix) })
}

// newlyNamed keeps the records of gone that changes can have left behind a name for: those the changes
// removed, and those that something in the changes names. All others were put in order when they were removed.
func newlyNamed(gone map[RecordKey]goneRecord, changes []store.RecordChange) map[RecordKey]goneRecord {
	if len(gone) == 0 {
		return nil
	}
	named := map[string]bool{}
	out := map[RecordKey]goneRecord{}
	byCatName := goneCategoryNames(gone)
	markCatName := func(name string) {
		for _, key := range byCatName[strings.ToLower(name)] {
			out[key] = gone[key]
		}
	}
	for _, c := range changes {
		key := RecordKey{Table: c.Table, ID: c.ID}
		if g, ok := gone[key]; ok && c.After == nil {
			out[key] = g
		}
		if c.After != nil && c.Table != auditLogTable {
			named[c.ID[strings.LastIndex(c.ID, ":")+1:]] = true
			namedIn(c.After, func(id string) {
				named[id] = true
				if len(byCatName) > 0 {
					markCatName(id)
				}
			})
			if len(byCatName) > 0 {
				markJSONCatNames(c.Table, c.After, markCatName)
			}
		}
	}
	for key, g := range gone {
		if named[key.ID] {
			out[key] = g
		}
	}
	// Keep deleted ancestor categories of any kept category so ended-budget retention and
	// reparenting can walk the full deleted chain even when the deletion was not in changes.
	catTable := kernel.Categories.Table()
	goneParent := goneCategoryParents(gone)
	for _, key := range sortedKeys(out) {
		if key.Table != catTable {
			continue
		}
		seen := map[string]bool{key.ID: true}
		for p := goneParent[key.ID]; p != "" && !seen[p]; p = goneParent[p] {
			seen[p] = true
			pkey := RecordKey{Table: catTable, ID: p}
			if g, ok := gone[pkey]; ok {
				out[pkey] = g
			}
		}
	}
	return out
}

// repairGone puts everything in order that names one of the records of gone, and records each repair in
// Activity, so that every device ends with the same books and the same report.
func repairGone(ds *store.Dataset, gone map[RecordKey]goneRecord) ([]store.RecordChange, error) {
	allGone := gone
	goneParent := goneCategoryParents(allGone)
	gone, err := stillNamed(ds, gone)
	if err != nil {
		return nil, err
	}
	merges := mergesOf(ds)
	revival := planCategoryRevivals(ds, allGone, gone, merges)
	merges = revival.merges
	if len(gone) == 0 && revival.empty() {
		return nil, nil
	}
	payments, err := paymentsForGoals(ds, gone)
	if err != nil {
		return nil, err
	}
	before := *ds
	before.Transactions = slices.Concat(ds.Transactions, payments)
	repaired, changes, err := inKernel(before, func(tx *kernel.Tx) error {
		if err := applyCategoryRevival(tx, revival); err != nil {
			return fmt.Errorf("syncengine: keep surviving merged categories: %w", err)
		}
		for _, payment := range payments {
			if _, err := kernel.Delete(tx, kernel.Transactions, payment.ID); err != nil {
				return err
			}
		}
		for _, step := range forgetting {
			var here []goneRecord
			for _, key := range sortedKeys(gone) {
				if key.Table == step.table {
					here = append(here, gone[key])
				}
			}
			if len(here) == 0 {
				continue
			}
			if step.table == kernel.Categories.Table() {
				for _, g := range here {
					into, err := mergedInto(tx, g.key.ID, merges)
					if err != nil {
						return err
					}
					if into == "" {
						if err := keepEndedBudgetChildren(tx, ds.AuditEntries, g.key.ID, goneParent); err != nil {
							return fmt.Errorf("syncengine: keep concurrent subcategories in ended budgets: %w", err)
						}
					}
				}
				if err := forgetCategories(tx, here, merges, goneParent); err != nil {
					return fmt.Errorf("syncengine: take %s that are gone out of other records: %w", step.table, err)
				}
			} else if err := step.forget(tx, here, merges); err != nil {
				return fmt.Errorf("syncengine: take %s that are gone out of other records: %w", step.table, err)
			}
			for _, g := range here {
				if err := kernel.LetGo(tx, step.table, g.key.ID, ""); err != nil {
					return fmt.Errorf("syncengine: take %s that are gone out of settings: %w", step.table, err)
				}
			}
		}
		return nil
	})
	changes = slices.DeleteFunc(changes, func(c store.RecordChange) bool {
		return c.Table == transactionTable && slices.ContainsFunc(payments, func(t domain.Transaction) bool { return t.ID == c.ID })
	})
	if err != nil || len(changes) == 0 {
		return nil, err
	}
	touched := recordTimes(ds.AuditEntries)
	byCatName := goneCategoryNames(gone)
	since := make(map[RecordKey]time.Time, len(changes))
	for _, c := range changes {
		key := RecordKey{Table: c.Table, ID: c.ID}
		last := touched[key]
		bump := func(k RecordKey) {
			if g, ok := gone[k]; ok && g.at.After(last) {
				last = g.at
			}
		}
		namedIn(c.Before, func(id string) {
			for _, step := range forgetting {
				bump(RecordKey{Table: step.table, ID: id})
			}
			for _, k := range byCatName[strings.ToLower(id)] {
				bump(k)
			}
		})
		if len(byCatName) > 0 {
			markJSONCatNames(c.Table, c.Before, func(name string) {
				for _, k := range byCatName[strings.ToLower(name)] {
					bump(k)
				}
			})
		}
		since[key] = last
	}
	takeOver(ds, repaired)
	return addRepairEntries(ds, sortedChanges(changes), func(k RecordKey) time.Time { return since[k] })
}

// takeOver makes ds the household that inKernel returned. The history and the settings of the device are not in it.
func takeOver(ds *store.Dataset, repaired store.Dataset) {
	repaired.AuditEntries = ds.AuditEntries
	settings := ds.Settings
	settings.DefaultAccountID = repaired.Settings.DefaultAccountID
	repaired.Settings = settings
	*ds = repaired
}

// paymentsForGoals returns the payments of gone as they were. The repair removes them once more, so that
// goals.spend, the reaction of goals, sees it: a purchase gives its money back to the goal that paid it,
// and one whose refund is gone takes it again. What nobody knows any more is told by the goal itself.
func paymentsForGoals(ds *store.Dataset, gone map[RecordKey]goneRecord) ([]domain.Transaction, error) {
	if !slices.ContainsFunc(ds.Goals, goalmath.Follows) {
		return nil, nil
	}
	var out []domain.Transaction
	for _, key := range sortedKeys(gone) {
		if key.Table != transactionTable {
			continue
		}
		t := domain.Transaction{ID: key.ID}
		if record := gone[key].record; record != nil {
			if err := json.Unmarshal(record, &t); err != nil {
				return nil, fmt.Errorf("syncengine: read payment %s that is gone: %w", key.ID, err)
			}
			out = append(out, t)
			continue
		}
		for _, goal := range ds.Goals {
			for _, move := range goal.Moves {
				if move.TransactionID == key.ID {
					t.Date, t.Payee = move.Day, move.Payee
				}
			}
			if goalmath.Follows(goal) {
				t.Amount = money.Zero(goal.TargetAmount.Currency)
			}
		}
		out = append(out, t)
	}
	return out, nil
}

// inKernel runs a plan of the kernel on a copy of ds, with the reactions that make goals follow payments,
// and returns the copy with what changed.
func inKernel(ds store.Dataset, plan func(*kernel.Tx) error) (store.Dataset, []store.RecordChange, error) {
	db, err := store.NewMemory()
	if err != nil {
		return ds, nil, fmt.Errorf("syncengine: open a store for repairs: %w", err)
	}
	defer db.Close()
	past := ds.AuditEntries
	ds.AuditEntries = nil // no plan reads them, and there can be many
	if err := db.Load(ds); err != nil {
		return ds, nil, fmt.Errorf("syncengine: load the household for repairs: %w", err)
	}
	host := upkeep{db: db, at: goalDay(&store.Dataset{Goals: ds.Goals, AuditEntries: past})}
	k, err := kernel.New(kernel.Config{Storage: host, Clock: host, Identity: host, Reactions: goals.Reactions()})
	if err != nil {
		return ds, nil, err
	}
	receipt, err := k.Do(context.Background(), kernel.Command{Name: repairCommand, Needs: kernel.ManageMembers, Plan: plan})
	if err != nil {
		return ds, nil, err
	}
	var changes []store.RecordChange
	for _, c := range receipt.Changes {
		if c.Table != auditLogTable {
			changes = append(changes, store.RecordChange{Table: c.Table, ID: c.ID, Before: c.Before, After: c.After})
		}
	}
	out, err := db.Snapshot()
	if err != nil {
		return ds, nil, fmt.Errorf("syncengine: read the repaired household: %w", err)
	}
	return out, changes, nil
}

// upkeep is the host of a kernel that sync runs for a moment.
type upkeep struct {
	db *store.SQLiteStore
	at time.Time
}

func (u upkeep) Now() time.Time      { return u.at }
func (u upkeep) Actor() kernel.Actor { return kernel.Actor{Role: domain.RoleOwner} }

func (u upkeep) Version(context.Context) (kernel.Version, error) {
	cursor, err := u.db.ChangeCursor()
	return kernel.Version(cursor), err
}

func (u upkeep) List(ctx context.Context, at kernel.Version, table string) ([]kernel.Record, error) {
	rows, cursor, err := u.db.ListRecords(ctx, table)
	if err != nil {
		return nil, err
	}
	if kernel.Version(cursor) != at {
		return nil, kernel.ErrStale
	}
	records := make([]kernel.Record, len(rows))
	for i, row := range rows {
		records[i] = kernel.Record(row)
	}
	return records, nil
}

func (u upkeep) Get(ctx context.Context, at kernel.Version, table, id string) (json.RawMessage, error) {
	row, cursor, err := u.db.GetRecord(ctx, table, id)
	if err == nil && kernel.Version(cursor) != at {
		err = kernel.ErrStale
	}
	return row.Data, err
}

func (u upkeep) Commit(ctx context.Context, base kernel.Version, changes []kernel.Change) (kernel.Version, error) {
	rows := make([]store.RecordChange, len(changes))
	for i, c := range changes {
		rows[i] = store.RecordChange(c)
	}
	next, err := u.db.CommitAt(ctx, uint64(base), rows)
	if errors.Is(err, store.ErrStaleCommit) {
		err = kernel.ErrStale
	}
	return kernel.Version(next), err
}

// mergesOf returns which category went into which, from the value that merging writes and, for merges of
// earlier versions, from history.
func mergesOf(ds *store.Dataset) map[string]string {
	merges := map[string]string{}
	if raw := ds.KV[categoryMergesKey]; raw != "" && json.Unmarshal([]byte(raw), &merges) != nil {
		merges = map[string]string{}
	}
	for _, e := range ds.AuditEntries {
		if e.Whole || e.Command != "categories.merge" {
			continue
		}
		var from, into string
		for _, c := range e.Changes {
			switch {
			case c.Table != categoryTable:
			case c.Removed():
				from = c.ID
			case c.Added():
				into = c.ID
			}
		}
		if from == "" || merges[from] != "" {
			continue
		}
		if into = cmp.Or(into, inferMergeTarget(e.Changes, from)); into != "" {
			merges[from] = into
		}
	}
	return merges
}

func inferMergeTarget(changes auditlog.Changes, from string) string {
	for _, c := range changes {
		for _, f := range c.Fields {
			if f.Key != "categoryId" && f.Key != "SetCategoryID" && f.Key != "parentId" {
				continue
			}
			var before, after string
			if json.Unmarshal(f.Before, &before) == nil && before == from && json.Unmarshal(f.After, &after) == nil && after != "" && after != from {
				return after
			}
		}
	}
	return ""
}

// repairPostMerge makes the records fit together again after two whole households were merged. It returns its changes and the
// bills that were paid twice.
func repairPostMerge(mergedDS *store.Dataset, localDS, serverDS store.Dataset, localPending []store.RecordChange, refTime time.Time) ([]store.RecordChange, []PaidTwice, error) {
	news := onlyIn(mergedDS.AuditEntries, localDS.AuditEntries) // what others did to an account is also news here
	turnedRepairs, turned, err := repairForms(mergedDS, localDS, serverDS, func() (store.Dataset, store.Dataset, error) { return localDS, serverDS, nil })
	if err != nil {
		return nil, nil, err
	}
	groupRepairs, err := repairGroups(mergedDS)
	if err != nil {
		return nil, nil, err
	}
	goneRepairs, err := repairGone(mergedDS, goneFrom(mergedDS, removedBetween([]store.Dataset{localDS, serverDS}, mergedDS)))
	if err != nil {
		return nil, nil, err
	}
	stays := make(map[string]bool, len(mergedDS.AuditEntries))
	for _, e := range mergedDS.AuditEntries {
		stays[e.ID] = true
	}
	own, others := pendingAuditPartition(localDS.AuditEntries, serverDS.AuditEntries, localPending, refTime)
	own, others = onlyIn(own, serverDS.AuditEntries), onlyIn(others, localDS.AuditEntries)
	there := func(id string) bool { return stays[id] }
	gaveWay, way, err := giveWay(mergedDS, own, others, there)
	if err != nil {
		return nil, nil, err
	}
	workedOut, sides, err := workOutAgain(mergedDS, localDS, serverDS, own, others, there, way.gone)
	if err != nil {
		return nil, nil, err
	}
	loanRepairs, err := repairLoans(mergedDS, refTime, sides...)
	if err != nil {
		return nil, nil, err
	}
	saidRepairs, err := repairSaid(mergedDS, localDS, serverDS)
	if err != nil {
		return nil, nil, err
	}
	billRepairs, err := repairBillDebts(mergedDS)
	if err != nil {
		return nil, nil, err
	}
	moneyBackRepairs, err := repairMoneyBack(mergedDS)
	if err != nil {
		return nil, nil, err
	}
	badRefundRepairs, err := repairRefundLinks(mergedDS)
	if err != nil {
		return nil, nil, err
	}
	moneyBackRepairs = append(moneyBackRepairs, badRefundRepairs...)
	goalRepairs, err := repairGoals(mergedDS, goalSides(sides, own, others)...)
	if err != nil {
		return nil, nil, err
	}
	// A command that was sent and that another device dropped since is sent again with the result.
	unsent := onlyIn(mergedDS.AuditEntries, serverDS.AuditEntries)
	runRepairs, twice, err := repairRuns(mergedDS, own, others, recordIn(localDS), recordIn(serverDS), there, unsent)
	if err != nil {
		return nil, nil, err
	}
	weekRepairs, err := repairWeeks(mergedDS, refTime)
	if err != nil {
		return nil, nil, err
	}
	forgotten, err := forgetGivenWay(mergedDS, own, others, unsent, serverDS.KV[bills.PaidKey])
	if err != nil {
		return nil, nil, err
	}
	opened, statements, err := repairStatements(mergedDS, localDS, serverDS)
	if err != nil {
		return nil, nil, err
	}
	baseRepairs, err := repairBaseCurrency(mergedDS, localDS, serverDS)
	if err != nil {
		return nil, nil, err
	}
	return slices.Concat(turnedRepairs, groupRepairs, goneRepairs, gaveWay, workedOut, loanRepairs, saidRepairs, billRepairs, moneyBackRepairs, goalRepairs, runRepairs, weekRepairs, forgotten, opened, baseRepairs), slices.Concat(TurnedBackIn(news), PartedIn(news), turned, way.twice, twice, statements), nil
}
