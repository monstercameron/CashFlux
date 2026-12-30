// SPDX-License-Identifier: MIT

package syncengine

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/monstercameron/CashFlux/internal/aispend"
	"github.com/monstercameron/CashFlux/internal/auditlog"
	"github.com/monstercameron/CashFlux/internal/conflictcheckpoint"
	"github.com/monstercameron/CashFlux/internal/customfields"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/rules"
	"github.com/monstercameron/CashFlux/internal/store"
	"github.com/monstercameron/CashFlux/internal/workflow"
)

func unionByID[T any](base, overlay []T, idOf func(T) string) []T {
	if len(base) == 0 {
		return overlay
	}
	if len(overlay) == 0 {
		return base
	}
	index := make(map[string]int, len(base)+len(overlay))
	out := make([]T, 0, len(base)+len(overlay))
	for _, item := range base {
		k := idOf(item)
		if k != "" {
			index[k] = len(out)
		}
		out = append(out, item)
	}
	for _, item := range overlay {
		k := idOf(item)
		if k != "" {
			if pos, exists := index[k]; exists {
				out[pos] = item
				continue
			}
			index[k] = len(out)
		}
		out = append(out, item)
	}
	return out
}

func mergeAuditEntries(base, overlay []auditlog.Entry) []auditlog.Entry {
	if len(base) == 0 {
		return overlay
	}
	if len(overlay) == 0 {
		return base
	}
	index := make(map[string]int, len(base)+len(overlay))
	out := make([]auditlog.Entry, 0, len(base)+len(overlay))
	for _, item := range base {
		if item.ID != "" {
			index[item.ID] = len(out)
		}
		out = append(out, item)
	}
	for _, item := range overlay {
		if item.ID != "" {
			if pos, exists := index[item.ID]; exists {
				if IsUpkeep(item.Command) && item.Command == out[pos].Command && out[pos].At.Before(item.At) {
					continue
				}
				// Never overwrite an entry that still has its field values with a pruned copy.
				if !out[pos].Dropped && !out[pos].Whole && (item.Dropped || item.Whole) {
					continue
				}
				out[pos] = item
				continue
			}
			index[item.ID] = len(out)
		}
		out = append(out, item)
	}
	return out
}

func mergeMap(base, overlay map[string]string) map[string]string {
	if len(base) == 0 && len(overlay) == 0 {
		return nil
	}
	out := make(map[string]string, len(base)+len(overlay))
	for k, v := range base {
		out[k] = v
	}
	for k, v := range overlay {
		out[k] = v
	}
	return out
}

func mergeTypedDatasetsFull(base, overlay store.Dataset) store.Dataset {
	out := overlay
	if base.SchemaVersion > out.SchemaVersion {
		out.SchemaVersion = base.SchemaVersion
	}
	out.Members = unionByID(base.Members, overlay.Members, func(v domain.Member) string { return v.ID })
	out.Accounts = unionByID(base.Accounts, overlay.Accounts, func(v domain.Account) string { return v.ID })
	out.Categories = unionByID(base.Categories, overlay.Categories, func(v domain.Category) string { return v.ID })
	out.Transactions = unionByID(base.Transactions, overlay.Transactions, func(v domain.Transaction) string { return v.ID })
	out.Budgets = unionByID(base.Budgets, overlay.Budgets, func(v domain.Budget) string { return v.ID })
	out.Goals = unionByID(base.Goals, overlay.Goals, func(v domain.Goal) string { return v.ID })
	out.Holdings = unionByID(base.Holdings, overlay.Holdings, func(v domain.Holding) string { return v.ID })
	out.RealizedSales = unionByID(base.RealizedSales, overlay.RealizedSales, func(v domain.RealizedSale) string { return v.ID })
	out.BalanceSnapshots = unionByID(base.BalanceSnapshots, overlay.BalanceSnapshots, func(v domain.BalanceSnapshot) string { return v.ID })
	out.Tasks = unionByID(base.Tasks, overlay.Tasks, func(v domain.Task) string { return v.ID })
	out.CustomFields = unionByID(base.CustomFields, overlay.CustomFields, func(v customfields.Def) string { return v.ID })
	out.Rules = unionByID(base.Rules, overlay.Rules, func(v rules.Rule) string { return v.ID })
	out.Documents = unionByID(base.Documents, overlay.Documents, func(v domain.Document) string { return v.ID })
	out.SavedInsights = unionByID(base.SavedInsights, overlay.SavedInsights, func(v domain.SavedInsight) string { return v.ID })
	out.Conversations = unionByID(base.Conversations, overlay.Conversations, func(v domain.Conversation) string { return v.ID })
	out.Recurring = unionByID(base.Recurring, overlay.Recurring, func(v domain.Recurring) string { return v.ID })
	out.AllocProfiles = unionByID(base.AllocProfiles, overlay.AllocProfiles, func(v domain.AllocationProfile) string { return v.ID })
	out.Formulas = unionByID(base.Formulas, overlay.Formulas, func(v domain.Formula) string { return v.ID })
	out.Plans = unionByID(base.Plans, overlay.Plans, func(v domain.Plan) string { return v.ID })
	out.CustomPages = unionByID(base.CustomPages, overlay.CustomPages, func(v domain.CustomPage) string { return v.ID })
	out.Placements = unionByID(base.Placements, overlay.Placements, func(v domain.Placement) string { return v.Surface + "/" + v.ID })
	out.Molecules = unionByID(base.Molecules, overlay.Molecules, func(v domain.Molecule) string { return v.Name })
	out.Artifacts = unionByID(base.Artifacts, overlay.Artifacts, func(v domain.Artifact) string { return v.ID })
	out.Workflows = unionByID(base.Workflows, overlay.Workflows, func(v workflow.Workflow) string { return v.ID })
	out.WorkflowRuns = unionByID(base.WorkflowRuns, overlay.WorkflowRuns, func(v workflow.Run) string { return v.ID })
	out.SharedExpenses = unionByID(base.SharedExpenses, overlay.SharedExpenses, func(v domain.SharedExpense) string { return v.ID })
	out.Settlements = unionByID(base.Settlements, overlay.Settlements, func(v domain.Settlement) string { return v.ID })
	out.Earmarks = unionByID(base.Earmarks, overlay.Earmarks, func(v domain.Earmark) string { return v.ID })
	out.TxnLinks = unionByID(base.TxnLinks, overlay.TxnLinks, func(v domain.TxnLink) string { return v.ID })
	out.Events = unionByID(base.Events, overlay.Events, func(v domain.Event) string { return v.ID })
	out.AccountGroups = unionByID(base.AccountGroups, overlay.AccountGroups, func(v domain.AccountGroup) string { return v.ID })
	out.SweepRules = unionByID(base.SweepRules, overlay.SweepRules, func(v domain.SweepRule) string { return v.ID })
	out.Institutions = unionByID(base.Institutions, overlay.Institutions, func(v domain.Institution) string { return v.ID })
	out.PayeeAliases = unionByID(base.PayeeAliases, overlay.PayeeAliases, func(v domain.PayeeAlias) string { return v.ID })
	out.SubscriptionIgnores = unionByID(base.SubscriptionIgnores, overlay.SubscriptionIgnores, func(v domain.SubscriptionIgnore) string { return v.ID })
	out.SubscriptionCancellations = unionByID(base.SubscriptionCancellations, overlay.SubscriptionCancellations, func(v domain.SubscriptionCancellation) string { return v.ID })
	out.DebtPaymentLinks = unionByID(base.DebtPaymentLinks, overlay.DebtPaymentLinks, func(v domain.DebtPaymentLink) string { return v.ID })
	out.DebtPayeeRules = unionByID(base.DebtPayeeRules, overlay.DebtPayeeRules, func(v domain.DebtPayeeRule) string { return v.ID })
	out.AuditEntries = mergeAuditEntries(base.AuditEntries, overlay.AuditEntries)
	out.TransferOperations = unionByID(base.TransferOperations, overlay.TransferOperations, func(v store.TransferOperationReceipt) string { return v.ID })
	out.KV = mergeMap(base.KV, overlay.KV)
	out.SettingsKV = mergeMap(base.SettingsKV, overlay.SettingsKV)
	if len(base.Settings.AISpend) > 0 || len(overlay.Settings.AISpend) > 0 {
		out.Settings.AISpend = unionByID(base.Settings.AISpend, overlay.Settings.AISpend, func(v aispend.Bucket) string { return v.Month.Format("2006-01") + "/" + v.Feature })
	}
	return out
}

// DatasetToCheckpointSnapshot projects a decrypted store.Dataset JSON onto a
// deterministic conflictcheckpoint.Snapshot and entity counts so the conflict
// UI can display exact human-readable diffs between local and server copies.
func DatasetToCheckpointSnapshot(rawJSON []byte) (conflictcheckpoint.Snapshot, map[string]int, error) {
	if len(rawJSON) == 0 {
		return conflictcheckpoint.Snapshot{Available: false}, nil, nil
	}
	ds, err := store.Import(rawJSON)
	if err != nil {
		return conflictcheckpoint.Snapshot{Available: false}, nil, fmt.Errorf("syncengine: decode dataset for checkpoint: %w", err)
	}
	counts := map[string]int{
		"accounts":     len(ds.Accounts),
		"categories":   len(ds.Categories),
		"transactions": len(ds.Transactions),
		"budgets":      len(ds.Budgets),
		"goals":        len(ds.Goals),
		"tasks":        len(ds.Tasks),
		"recurring":    len(ds.Recurring),
		"artifacts":    len(ds.Artifacts),
	}
	var records []conflictcheckpoint.Record
	addRecord := func(entity, id, label string, v any) error {
		values, err := recordSnapshotValues(v)
		if err != nil {
			return fmt.Errorf("syncengine: snapshot %s %s: %w", entity, id, err)
		}
		records = append(records, conflictcheckpoint.Record{
			Entity: entity,
			ID:     id,
			Label:  label,
			Values: values,
		})
		return nil
	}
	for _, a := range ds.Accounts {
		if err := addRecord("account", a.ID, strings.TrimSpace(a.Name), a); err != nil {
			return conflictcheckpoint.Snapshot{Available: false}, nil, err
		}
	}
	for _, c := range ds.Categories {
		if err := addRecord("category", c.ID, strings.TrimSpace(c.Name), c); err != nil {
			return conflictcheckpoint.Snapshot{Available: false}, nil, err
		}
	}
	for _, tx := range ds.Transactions {
		label := strings.TrimSpace(tx.Payee)
		if label == "" {
			label = strings.TrimSpace(tx.Desc)
		}
		if label == "" {
			label = tx.ID
		}
		fullLabel := fmt.Sprintf("%s (%s, %d %s)", label, tx.Date.Format("2006-01-02"), tx.Amount.Amount, tx.Amount.Currency)
		if err := addRecord("transaction", tx.ID, fullLabel, tx); err != nil {
			return conflictcheckpoint.Snapshot{Available: false}, nil, err
		}
	}
	for _, b := range ds.Budgets {
		fullLabel := fmt.Sprintf("%s (%d %s)", b.Name, b.Limit.Amount, b.Limit.Currency)
		if err := addRecord("budget", b.ID, fullLabel, b); err != nil {
			return conflictcheckpoint.Snapshot{Available: false}, nil, err
		}
	}
	for _, g := range ds.Goals {
		if err := addRecord("goal", g.ID, strings.TrimSpace(g.Name), g); err != nil {
			return conflictcheckpoint.Snapshot{Available: false}, nil, err
		}
	}
	for _, tk := range ds.Tasks {
		if err := addRecord("task", tk.ID, strings.TrimSpace(tk.Title), tk); err != nil {
			return conflictcheckpoint.Snapshot{Available: false}, nil, err
		}
	}
	for _, rec := range ds.Recurring {
		if err := addRecord("recurring", rec.ID, strings.TrimSpace(rec.Label), rec); err != nil {
			return conflictcheckpoint.Snapshot{Available: false}, nil, err
		}
	}
	return conflictcheckpoint.Snapshot{Available: true, Records: records}, counts, nil
}

// recordSnapshotValues projects every JSON-serialized field of a synced record into a deterministic
// string map so no existing or future record field can be silently omitted from conflict diffs.
func recordSnapshotValues(v any) (map[string]string, error) {
	raw, err := json.Marshal(v)
	if err != nil {
		return nil, err
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(raw, &fields); err != nil {
		return nil, err
	}
	out := make(map[string]string, len(fields))
	for k, val := range fields {
		out[k] = string(val)
	}
	return out, nil
}

// CompareDatasetSnapshots compares local and server dataset JSON snapshots,
// distinguishing revision-only equivalent copies from differences in fields
// outside the summarized record list.
func CompareDatasetSnapshots(localJSON, serverJSON []byte) (conflictcheckpoint.Comparison, error) {
	localSnap, _, err := DatasetToCheckpointSnapshot(localJSON)
	if err != nil {
		return conflictcheckpoint.Comparison{}, err
	}
	serverSnap, _, err := DatasetToCheckpointSnapshot(serverJSON)
	if err != nil {
		return conflictcheckpoint.Comparison{}, err
	}
	cmp, err := conflictcheckpoint.Compare(localSnap, serverSnap)
	if err != nil || !cmp.Available {
		return cmp, err
	}
	if len(cmp.Changes) == 0 {
		localDS, errL := store.Import(localJSON)
		serverDS, errS := store.Import(serverJSON)
		if errL == nil && errS == nil {
			canonL, e1 := store.Export(localDS)
			canonS, e2 := store.Export(serverDS)
			if e1 == nil && e2 == nil {
				if string(canonL) == string(canonS) {
					cmp.SnapshotsEquivalent = true
				} else {
					cmp.HasUnshownDifferences = true
				}
			}
		}
	}
	return cmp, nil
}
