// SPDX-License-Identifier: MIT

package syncengine

import (
	"encoding/json"
	"maps"
	"slices"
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
// empty "no category" when the category was removed), and records each repair in Activity so that
// every device ends with the same books and the same report.
func repairGoneCategories(ds *store.Dataset, removedHint map[string]bool) ([]store.RecordChange, error) {
	have := make(map[string]bool, len(ds.Categories))
	for _, c := range ds.Categories {
		have[c.ID] = true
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
	resolve := func(id string) (toID string, gone bool) {
		if id == "" || have[id] || !removed[id] {
			return id, false
		}
		cur := id
		seen := map[string]bool{cur: true}
		for {
			next := merges[cur]
			if next == "" || seen[next] {
				return "", true
			}
			if have[next] {
				return next, true
			}
			seen[next] = true
			cur = next
		}
	}

	var items []store.RecordChange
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
	touched := recordTimes(ds.AuditEntries)
	return addRepairEntries(ds, sortedChanges(items), func(k RecordKey) time.Time {
		if last := touched[k]; last.After(baseAt) {
			return last
		}
		return baseAt
	})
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

type categoryResolver func(id string) (toID string, gone bool)

func repairCategoryTransactions(ds *store.Dataset, resolve categoryResolver, out []store.RecordChange) ([]store.RecordChange, error) {
	for i := range ds.Transactions {
		tx := ds.Transactions[i]
		changed := false
		if toID, gone := resolve(tx.CategoryID); gone {
			tx.CategoryID = toID
			changed = true
		}
		if len(tx.Splits) > 0 {
			splits := slices.Clone(tx.Splits)
			splitChanged := false
			for j := range splits {
				if toID, gone := resolve(splits[j].CategoryID); gone {
					splits[j].CategoryID = toID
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
		out = append(out, store.RecordChange{Table: transactionTable, ID: tx.ID, Before: beforeRaw, After: afterRaw})
	}
	return out, nil
}

func repairCategoryBudgets(ds *store.Dataset, resolve categoryResolver, out []store.RecordChange) ([]store.RecordChange, error) {
	for i := range ds.Budgets {
		b := ds.Budgets[i]
		changed := false
		if toID, gone := resolve(b.CategoryID); gone {
			b.CategoryID = toID
			changed = true
		}
		if len(b.CategoryIDs) > 0 {
			next := make([]string, 0, len(b.CategoryIDs))
			seen := map[string]bool{}
			listChanged := false
			for _, cid := range b.CategoryIDs {
				if toID, gone := resolve(cid); gone {
					listChanged, changed = true, true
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
		out = append(out, store.RecordChange{Table: budgetTable, ID: b.ID, Before: beforeRaw, After: afterRaw})
	}
	return out, nil
}

func repairCategoryRulesAndBills(ds *store.Dataset, resolve categoryResolver, out []store.RecordChange) ([]store.RecordChange, error) {
	for i := range ds.Rules {
		r := ds.Rules[i]
		toID, gone := resolve(r.SetCategoryID)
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
		out = append(out, store.RecordChange{Table: ruleTable, ID: r.ID, Before: beforeRaw, After: afterRaw})
	}
	for i := range ds.Recurring {
		rec := ds.Recurring[i]
		toID, gone := resolve(rec.CategoryID)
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
		out = append(out, store.RecordChange{Table: recurringTable, ID: rec.ID, Before: beforeRaw, After: afterRaw})
	}
	return out, nil
}

func repairCategoryTemplates(ds *store.Dataset, resolve categoryResolver, out []store.RecordChange) ([]store.RecordChange, error) {
	raw := ds.KV[txntemplate.Key]
	if raw == "" {
		return out, nil
	}
	var saved txntemplate.Store
	if err := json.Unmarshal([]byte(raw), &saved); err != nil {
		return out, nil
	}
	changed := false
	for i := range saved.Items {
		if toID, gone := resolve(saved.Items[i].CategoryID); gone {
			saved.Items[i].CategoryID = toID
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
	return append(out, store.RecordChange{Table: valueTable, ID: txntemplate.Key, Before: beforeRaw, After: afterRaw}), nil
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
	billRepairs, err := repairBillDebts(mergedDS)
	if err != nil {
		return nil, err
	}
	moneyBackRepairs, err := repairMoneyBack(mergedDS)
	if err != nil {
		return nil, err
	}
	return slices.Concat(loanRepairs, catRepairs, billRepairs, moneyBackRepairs), nil
}
