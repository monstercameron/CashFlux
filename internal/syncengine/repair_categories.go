// SPDX-License-Identifier: MIT

package syncengine

import (
	"cmp"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/monstercameron/CashFlux/internal/auditlog"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/store"
	"github.com/monstercameron/CashFlux/internal/txntemplate"
)

const (
	categoryTable     = "categories"
	ruleTable         = "rules"
	recurringTable    = "recurring"
	categoryMergesKey = "cashflux:category-merges"
)

type repairedCategoryItem struct {
	table     string
	id        string
	name      string
	toID      string
	toName    string
	beforeRaw json.RawMessage
	afterRaw  json.RawMessage
}

func changesTouchCategoriesOrRefs(changes []store.RecordChange) bool {
	for _, c := range changes {
		switch c.Table {
		case categoryTable, transactionTable, budgetTable, ruleTable, recurringTable:
			return true
		case valueTable:
			if c.ID == txntemplate.Key || c.ID == categoryMergesKey {
				return true
			}
		}
	}
	return false
}

func deletedCategoriesInChanges(changes []store.RecordChange) map[string]bool {
	var out map[string]bool
	for _, c := range changes {
		if c.Table == categoryTable && c.After == nil {
			if out == nil {
				out = map[string]bool{}
			}
			out[c.ID] = true
		}
	}
	return out
}

func deletedCategoriesBetween(localDS, serverDS, mergedDS store.Dataset) map[string]bool {
	have := make(map[string]bool, len(mergedDS.Categories))
	for _, c := range mergedDS.Categories {
		have[c.ID] = true
	}
	var out map[string]bool
	for _, list := range [][]domain.Category{localDS.Categories, serverDS.Categories} {
		for _, c := range list {
			if !have[c.ID] {
				if out == nil {
					out = map[string]bool{}
				}
				out[c.ID] = true
			}
		}
	}
	return out
}

// repairGoneCategories moves references to deleted or merged categories in payments, split lines,
// budgets, rules, bills, and templates along to the surviving merge target (or clears them to
// empty "no category" when the category was removed), recording one deterministic Activity entry
// so every device converges to the exact same books and report.
func repairGoneCategories(ds *store.Dataset, removedHint map[string]bool) ([]store.RecordChange, error) {
	catNames := make(map[string]string, len(ds.Categories))
	for _, c := range ds.Categories {
		catNames[c.ID] = c.Name
	}
	merges, auditRemoved, baseAt := collectCategoryHistory(ds)
	removed := maps.Clone(removedHint)
	if removed == nil {
		removed = map[string]bool{}
	}
	for id := range merges {
		removed[id] = true
	}
	for id := range auditRemoved {
		removed[id] = true
	}
	if len(removed) == 0 {
		return nil, nil
	}
	resolve := func(id string) (toID, toName string, gone bool) {
		if id == "" {
			return "", "", false
		}
		if _, ok := catNames[id]; ok {
			return id, catNames[id], false
		}
		if !removed[id] {
			return id, "", false
		}
		cur := id
		seen := map[string]bool{cur: true}
		for {
			next := merges[cur]
			if next == "" || seen[next] {
				return "", "", true
			}
			if name, ok := catNames[next]; ok {
				return next, name, true
			}
			seen[next] = true
			cur = next
		}
	}

	var items []repairedCategoryItem
	var err error
	if items, err = repairCategoryTransactions(ds, resolve, items); err != nil {
		return nil, err
	}
	if items, err = repairCategoryBudgets(ds, resolve, items); err != nil {
		return nil, err
	}
	if items, err = repairCategoryRulesAndBills(ds, resolve, items); err != nil {
		return nil, err
	}
	if items, err = repairCategoryTemplates(ds, resolve, items); err != nil {
		return nil, err
	}
	if len(items) == 0 {
		return nil, nil
	}
	slices.SortFunc(items, func(a, b repairedCategoryItem) int {
		return cmp.Or(cmp.Compare(a.table, b.table), cmp.Compare(a.id, b.id))
	})
	changes := make([]store.RecordChange, 0, len(items)+1)
	for _, it := range items {
		changes = append(changes, store.RecordChange{
			Table:  it.table,
			ID:     it.id,
			Before: it.beforeRaw,
			After:  it.afterRaw,
		})
	}
	entry, auditCh, err := buildCategoryRepairAuditEntry(items, baseAt)
	if err != nil {
		return nil, err
	}
	if !slices.ContainsFunc(ds.AuditEntries, func(e auditlog.Entry) bool { return e.ID == entry.ID }) {
		ds.AuditEntries = append(ds.AuditEntries, entry)
	}
	changes = append(changes, auditCh)
	return changes, nil
}

func collectCategoryHistory(ds *store.Dataset) (merges map[string]string, removed map[string]bool, baseAt time.Time) {
	merges = map[string]string{}
	removed = map[string]bool{}
	if raw := ds.KV[categoryMergesKey]; raw != "" {
		_ = json.Unmarshal([]byte(raw), &merges)
	}
	for _, e := range ds.AuditEntries {
		if e.Whole {
			continue
		}
		var fromID, toID string
		for _, c := range e.Changes {
			if c.Table == categoryTable && c.Removed() {
				removed[c.ID] = true
				if e.At.After(baseAt) {
					baseAt = e.At
				}
				if e.Command == "categories.merge" {
					fromID = c.ID
				}
			}
			if e.Command == "categories.merge" && c.Table == categoryTable && c.Added() {
				toID = c.ID
			}
		}
		if e.Command == "categories.merge" && fromID != "" && merges[fromID] == "" {
			if toID == "" {
				toID = inferMergeTargetFromChanges(e.Changes, fromID)
			}
			if toID != "" {
				merges[fromID] = toID
			}
		}
	}
	return merges, removed, baseAt
}

func inferMergeTargetFromChanges(changes auditlog.Changes, fromID string) string {
	for _, c := range changes {
		for _, f := range c.Fields {
			if f.Key != "categoryId" && f.Key != "SetCategoryID" && f.Key != "parentId" {
				continue
			}
			var before, after string
			if json.Unmarshal(f.Before, &before) == nil && before == fromID && json.Unmarshal(f.After, &after) == nil && after != "" && after != fromID {
				return after
			}
		}
	}
	return ""
}

type categoryResolver func(id string) (toID, toName string, gone bool)

func repairCategoryTransactions(ds *store.Dataset, resolve categoryResolver, out []repairedCategoryItem) ([]repairedCategoryItem, error) {
	for i := range ds.Transactions {
		tx := ds.Transactions[i]
		changed := false
		var targetID, targetName string
		if toID, toName, gone := resolve(tx.CategoryID); gone {
			tx.CategoryID = toID
			targetID, targetName, changed = toID, toName, true
		}
		if len(tx.Splits) > 0 {
			splits := slices.Clone(tx.Splits)
			splitChanged := false
			for j := range splits {
				if toID, toName, gone := resolve(splits[j].CategoryID); gone {
					splits[j].CategoryID = toID
					if !changed {
						targetID, targetName = toID, toName
					}
					splitChanged, changed = true, true
				}
			}
			if splitChanged {
				tx.Splits = splits
			}
		}
		if !changed {
			continue
		}
		beforeRaw, err := json.Marshal(ds.Transactions[i])
		if err != nil {
			return nil, err
		}
		afterRaw, err := json.Marshal(tx)
		if err != nil {
			return nil, err
		}
		ds.Transactions[i] = tx
		out = append(out, repairedCategoryItem{
			table: transactionTable, id: tx.ID, name: cmp.Or(tx.Payee, tx.Desc, tx.ID),
			toID: targetID, toName: targetName, beforeRaw: beforeRaw, afterRaw: afterRaw,
		})
	}
	return out, nil
}

func repairCategoryBudgets(ds *store.Dataset, resolve categoryResolver, out []repairedCategoryItem) ([]repairedCategoryItem, error) {
	for i := range ds.Budgets {
		b := ds.Budgets[i]
		changed := false
		var targetID, targetName string
		if toID, toName, gone := resolve(b.CategoryID); gone {
			b.CategoryID = toID
			targetID, targetName, changed = toID, toName, true
		}
		if len(b.CategoryIDs) > 0 {
			next := make([]string, 0, len(b.CategoryIDs))
			seen := map[string]bool{}
			listChanged := false
			for _, cid := range b.CategoryIDs {
				if toID, toName, gone := resolve(cid); gone {
					listChanged, changed = true, true
					if targetID == "" {
						targetID, targetName = toID, toName
					}
					cid = toID
				}
				if cid != "" && !seen[cid] {
					seen[cid] = true
					next = append(next, cid)
				}
			}
			if listChanged {
				b.CategoryIDs = next
			}
		}
		if !changed {
			continue
		}
		beforeRaw, err := json.Marshal(ds.Budgets[i])
		if err != nil {
			return nil, err
		}
		afterRaw, err := json.Marshal(b)
		if err != nil {
			return nil, err
		}
		ds.Budgets[i] = b
		out = append(out, repairedCategoryItem{
			table: budgetTable, id: b.ID, name: cmp.Or(b.Name, b.ID),
			toID: targetID, toName: targetName, beforeRaw: beforeRaw, afterRaw: afterRaw,
		})
	}
	return out, nil
}

func repairCategoryRulesAndBills(ds *store.Dataset, resolve categoryResolver, out []repairedCategoryItem) ([]repairedCategoryItem, error) {
	for i := range ds.Rules {
		r := ds.Rules[i]
		toID, toName, gone := resolve(r.SetCategoryID)
		if !gone {
			continue
		}
		beforeRaw, err := json.Marshal(r)
		if err != nil {
			return nil, err
		}
		r.SetCategoryID = toID
		afterRaw, err := json.Marshal(r)
		if err != nil {
			return nil, err
		}
		ds.Rules[i] = r
		out = append(out, repairedCategoryItem{
			table: ruleTable, id: r.ID, name: cmp.Or(r.RenameDesc, r.Match, r.ID),
			toID: toID, toName: toName, beforeRaw: beforeRaw, afterRaw: afterRaw,
		})
	}
	for i := range ds.Recurring {
		rec := ds.Recurring[i]
		toID, toName, gone := resolve(rec.CategoryID)
		if !gone {
			continue
		}
		beforeRaw, err := json.Marshal(rec)
		if err != nil {
			return nil, err
		}
		rec.CategoryID = toID
		afterRaw, err := json.Marshal(rec)
		if err != nil {
			return nil, err
		}
		ds.Recurring[i] = rec
		out = append(out, repairedCategoryItem{
			table: recurringTable, id: rec.ID, name: cmp.Or(rec.Label, rec.ID),
			toID: toID, toName: toName, beforeRaw: beforeRaw, afterRaw: afterRaw,
		})
	}
	return out, nil
}

func repairCategoryTemplates(ds *store.Dataset, resolve categoryResolver, out []repairedCategoryItem) ([]repairedCategoryItem, error) {
	raw := ds.KV[txntemplate.Key]
	if raw == "" {
		return out, nil
	}
	var saved txntemplate.Store
	if err := json.Unmarshal([]byte(raw), &saved); err != nil {
		return out, nil
	}
	changed := false
	var firstName, targetID, targetName string
	for i := range saved.Items {
		if toID, toName, gone := resolve(saved.Items[i].CategoryID); gone {
			saved.Items[i].CategoryID = toID
			if !changed {
				firstName, targetID, targetName = cmp.Or(saved.Items[i].Name, saved.Items[i].ID), toID, toName
			}
			changed = true
		}
	}
	if !changed {
		return out, nil
	}
	nextBytes, err := json.Marshal(saved)
	if err != nil {
		return nil, err
	}
	beforeRaw, err := json.Marshal(raw)
	if err != nil {
		return nil, err
	}
	afterRaw, err := json.Marshal(string(nextBytes))
	if err != nil {
		return nil, err
	}
	if ds.KV == nil {
		ds.KV = map[string]string{}
	}
	ds.KV[txntemplate.Key] = string(nextBytes)
	return append(out, repairedCategoryItem{
		table: valueTable, id: txntemplate.Key, name: cmp.Or(firstName, "Transaction templates"),
		toID: targetID, toName: targetName, beforeRaw: beforeRaw, afterRaw: afterRaw,
	}), nil
}

func buildCategoryRepairAuditEntry(items []repairedCategoryItem, baseAt time.Time) (auditlog.Entry, store.RecordChange, error) {
	h := sha256.New()
	changes := make(auditlog.Changes, 0, len(items))
	var names []string
	for _, it := range items {
		h.Write([]byte(it.table))
		h.Write([]byte{0})
		h.Write([]byte(it.id))
		h.Write([]byte{0})
		h.Write(it.afterRaw)
		h.Write([]byte{0})
		changes = append(changes, auditlog.RecordChange{
			Table:  it.table,
			ID:     it.id,
			Name:   it.name,
			Before: plainRecordCheck(it.beforeRaw),
			After:  plainRecordCheck(it.afterRaw),
		})
		if it.name != "" {
			names = append(names, it.name)
		}
	}
	summary := formatCategoryRepairSummary(items, names)
	at := baseAt.UTC().Add(time.Millisecond)
	if baseAt.IsZero() {
		at = time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	}
	entry := auditlog.Entry{
		ID:         "sync-cat-" + hex.EncodeToString(h.Sum(nil)[:9]),
		At:         at,
		Actor:      "system",
		Action:     "updated",
		EntityType: items[0].table,
		EntityID:   items[0].id,
		Summary:    summary,
		Command:    "sync.join",
		Needs:      "app",
		Changes:    changes,
	}
	raw, err := json.Marshal(entry)
	if err != nil {
		return auditlog.Entry{}, store.RecordChange{}, fmt.Errorf("syncengine: marshal category repair audit entry: %w", err)
	}
	return entry, store.RecordChange{Table: auditLogTable, ID: entry.ID, After: raw}, nil
}

func formatCategoryRepairSummary(items []repairedCategoryItem, names []string) string {
	shown := strings.Join(names[:min(len(names), 3)], ", ")
	if len(names) > 3 {
		shown = fmt.Sprintf("%s and %d more", shown, len(names)-3)
	}
	if items[0].toName != "" {
		return fmt.Sprintf("Moved %s to %s", shown, items[0].toName)
	}
	return fmt.Sprintf("Cleared deleted category from %s", shown)
}

func repairPostMerge(mergedDS *store.Dataset, localDS, serverDS store.Dataset, localPending []store.RecordChange, refTime time.Time) ([]store.RecordChange, error) {
	loanRepairs, err := repairLoanShares(mergedDS, touchedLoanMonthsFromDatasets(localDS, serverDS, *mergedDS, localPending), refTime)
	if err != nil {
		return nil, err
	}
	catRepairs, err := repairGoneCategories(mergedDS, deletedCategoriesBetween(localDS, serverDS, *mergedDS))
	if err != nil {
		return nil, err
	}
	return append(loanRepairs, catRepairs...), nil
}
