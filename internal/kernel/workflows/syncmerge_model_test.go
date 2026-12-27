// SPDX-License-Identifier: MIT

package workflows_test

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/auditlog"
	"github.com/monstercameron/CashFlux/internal/bills"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/syncengine"
	"github.com/monstercameron/CashFlux/internal/syncengine/synctest"
)

// TestSyncMergeModel walks all four guards of formal/workflows/SyncMerge.tla through the real
// syncengine.MergeDatasets and syncengine.ReconcileBatches implementation.
func TestSyncMergeModel(t *testing.T) {
	t0 := time.Date(2026, 5, 1, 9, 0, 0, 0, time.UTC)

	mustMarshal := func(v any) json.RawMessage {
		t.Helper()
		b, err := json.Marshal(v)
		if err != nil {
			t.Fatal(err)
		}
		return b
	}

	t.Run("RollbackLosingMark: PaidMarkMatchesPayment", func(t *testing.T) {
		due0 := time.Date(2026, 5, 1, 0, 0, 0, 0, time.UTC)
		due1 := time.Date(2026, 5, 2, 0, 0, 0, 0, time.UTC)
		acc := domain.Account{
			ID: "chk", Name: "Checking", Class: domain.ClassAsset, Type: domain.TypeChecking,
			Currency: "USD", OpeningBalance: money.New(100000, "USD"),
		}
		recBase := domain.Recurring{ID: "r0", Label: "Rent", Amount: money.New(150000, "USD"), Cadence: domain.CadenceMonthly, NextDue: due0, AccountID: "chk"}
		recB := recBase
		recB.Label = "Rent (renamed)"

		paidOnlyOther, err := bills.MarkPaid("", "r1", due1, t0)
		if err != nil {
			t.Fatal(err)
		}
		paidBoth, err := bills.MarkPaid(paidOnlyOther, bills.RecurringBill("r0"), due0, t0.Add(time.Second))
		if err != nil {
			t.Fatal(err)
		}
		payTx := domain.Transaction{
			ID: "tx-pay-r0", AccountID: "chk", Date: due0, Amount: money.New(-150000, "USD"), Payee: "Rent",
		}
		payEntry := auditlog.Entry{
			ID: "e-pay-r0", At: t0.Add(time.Second), Actor: "user", Action: "added", Command: "recurring.pay",
			Changes: auditlog.Changes{
				{Table: "transactions", ID: "tx-pay-r0", After: "h-tx"},
				{Table: "recurring", ID: "r0", Before: "h-r0-0", After: "h-r0-1"},
				{Table: "appkv", ID: bills.PaidKey, Before: "h-p0", After: "h-p1",
					Fields: []auditlog.FieldValues{{Key: "", Before: mustMarshal(paidOnlyOther), After: mustMarshal(paidBoth)}}},
			},
		}
		renameEntry := auditlog.Entry{
			ID: "e-rename-r0", At: t0.Add(2 * time.Second), Actor: "user", Action: "updated", Command: "recurring.edit",
			Changes: auditlog.Changes{{Table: "recurring", ID: "r0", Before: "h-r0-0", After: "h-r0-2"}},
		}

		// Server (A) paid r0; Local (B) renamed r0.
		serverRaw, err := synctest.ExportTables(map[string]map[string]json.RawMessage{
			"accounts":     {"chk": mustMarshal(acc)},
			"recurring":    {"r0": mustMarshal(recBase)},
			"transactions": {"tx-pay-r0": mustMarshal(payTx)},
			"appkv":        {bills.PaidKey: mustMarshal(paidBoth)},
			"audit_log":    {payEntry.ID: mustMarshal(payEntry)},
		})
		if err != nil {
			t.Fatal(err)
		}
		localRaw, err := synctest.ExportTables(map[string]map[string]json.RawMessage{
			"accounts":  {"chk": mustMarshal(acc)},
			"recurring": {"r0": mustMarshal(recB)},
			"appkv":     {bills.PaidKey: mustMarshal(paidOnlyOther)},
			"audit_log": {renameEntry.ID: mustMarshal(renameEntry)},
		})
		if err != nil {
			t.Fatal(err)
		}
		localPending := []syncengine.RecordChange{
			{Table: "recurring", ID: "r0", Before: mustMarshal(recBase), After: mustMarshal(recB)},
			{Table: "audit_log", ID: renameEntry.ID, After: mustMarshal(renameEntry)},
		}
		mergedRaw, _, err := syncengine.MergeDatasets(localRaw, serverRaw, localPending, []syncengine.RecordKey{{Table: "recurring", ID: "r0"}}, syncengine.PreferLocal)
		if err != nil {
			t.Fatal(err)
		}
		tables, err := synctest.ImportTables(mergedRaw)
		if err != nil {
			t.Fatal(err)
		}
		_, hasPayment := tables["transactions"]["tx-pay-r0"]
		var mergedPaid string
		if raw := tables["appkv"][bills.PaidKey]; len(raw) > 0 {
			_ = json.Unmarshal(raw, &mergedPaid)
		}
		isPaidFn, err := bills.IsPaid(mergedPaid)
		if err != nil {
			t.Fatal(err)
		}
		if isPaidFn(bills.RecurringBill("r0"), due0) != hasPayment {
			t.Fatalf("PaidMarkMatchesPayment violated: hasPayment=%v, paid=%v (%s)", hasPayment, isPaidFn(bills.RecurringBill("r0"), due0), mergedPaid)
		}
		if !isPaidFn("r1", due1) {
			t.Fatalf("unrelated mark r1 was dropped: %s", mergedPaid)
		}
	})

	t.Run("IgnoreIdenticalAuto: UnrelatedFollowupSurvivesIdenticalAuto", func(t *testing.T) {
		acc := domain.Account{
			ID: "chk", Name: "Checking", Class: domain.ClassAsset, Type: domain.TypeChecking,
			Currency: "USD", OpeningBalance: money.New(100000, "USD"),
		}
		autoTx := domain.Transaction{ID: "auto1", AccountID: "chk", Date: t0, Amount: money.New(-5000, "USD"), Payee: "Gym"}
		u1Before := domain.Transaction{ID: "u1", AccountID: "chk", Date: t0, Amount: money.New(-1000, "USD"), Payee: "Coffee"}
		u1After := u1Before
		u1After.Tags = []string{"morning"}
		autoTxTagged := autoTx
		autoTxTagged.Tags = []string{"morning"}

		autoA := auditlog.Entry{
			ID: "e-auto-a", At: t0, Actor: "system", Action: "added", Command: "recurring.postDue",
			Changes: auditlog.Changes{{Table: "transactions", ID: "auto1", After: "h-auto"}},
		}
		autoB := auditlog.Entry{
			ID: "e-auto-b", At: t0.Add(time.Second), Actor: "system", Action: "added", Command: "recurring.postDue",
			Changes: auditlog.Changes{{Table: "transactions", ID: "auto1", After: "h-auto"}},
		}
		bulkA := auditlog.Entry{
			ID: "e-bulk-a", At: t0.Add(2 * time.Second), Actor: "user", Action: "updated", Command: "transactions.bulkTag",
			Changes: auditlog.Changes{
				{Table: "transactions", ID: "auto1", Before: "h-auto", After: "h-auto-tag"},
				{Table: "transactions", ID: "u1", Before: "h-u1-0", After: "h-u1-1"},
			},
		}

		// Server (A) ran auto-post + tagged auto1 and u1; Local (B) only ran identical auto-post.
		serverRaw, err := synctest.ExportTables(map[string]map[string]json.RawMessage{
			"accounts":     {"chk": mustMarshal(acc)},
			"transactions": {"auto1": mustMarshal(autoTxTagged), "u1": mustMarshal(u1After)},
			"audit_log":    {autoA.ID: mustMarshal(autoA), bulkA.ID: mustMarshal(bulkA)},
		})
		if err != nil {
			t.Fatal(err)
		}
		localRaw, err := synctest.ExportTables(map[string]map[string]json.RawMessage{
			"accounts":     {"chk": mustMarshal(acc)},
			"transactions": {"auto1": mustMarshal(autoTx), "u1": mustMarshal(u1Before)},
			"audit_log":    {autoB.ID: mustMarshal(autoB)},
		})
		if err != nil {
			t.Fatal(err)
		}
		localPending := []syncengine.RecordChange{
			{Table: "transactions", ID: "auto1", After: mustMarshal(autoTx)},
			{Table: "audit_log", ID: autoB.ID, After: mustMarshal(autoB)},
		}
		mergedRaw, _, err := syncengine.MergeDatasets(localRaw, serverRaw, localPending, []syncengine.RecordKey{{Table: "transactions", ID: "auto1"}}, syncengine.PreferLocal)
		if err != nil {
			t.Fatal(err)
		}
		tables, err := synctest.ImportTables(mergedRaw)
		if err != nil {
			t.Fatal(err)
		}
		var gotU1 domain.Transaction
		if err := json.Unmarshal(tables["transactions"]["u1"], &gotU1); err != nil {
			t.Fatal(err)
		}
		if len(gotU1.Tags) != 1 || gotU1.Tags[0] != "morning" {
			t.Fatalf("UnrelatedFollowupSurvivesIdenticalAuto violated: u1 tags = %v, want [morning]", gotU1.Tags)
		}
	})

	t.Run("OnlyPendingAuditIsNew: TrimmedHistoryDoesNotDropUnrelatedEdit", func(t *testing.T) {
		acc := domain.Account{
			ID: "chk", Name: "Checking", Class: domain.ClassAsset, Type: domain.TypeChecking,
			Currency: "USD", OpeningBalance: money.New(100000, "USD"),
		}
		c1Base := domain.Transaction{ID: "c1", AccountID: "chk", Date: t0, Amount: money.New(-1000, "USD"), Payee: "C1"}
		c1A, c1B := c1Base, c1Base
		c1A.Note, c1B.Note = "from-a", "from-b"
		u2Base := domain.Transaction{ID: "u2", AccountID: "chk", Date: t0, Amount: money.New(-2000, "USD"), Payee: "U2"}
		u2A := u2Base
		u2A.Note = "keep-u2"

		oldBatch := auditlog.Entry{
			ID: "e-old-batch", At: t0.AddDate(-1, -1, 0), Actor: "user", Action: "updated", Command: "transactions.bulkTag",
			Changes: auditlog.Changes{
				{Table: "transactions", ID: "c1", Before: "h0", After: "h1"},
				{Table: "transactions", ID: "u2", Before: "h0", After: "h1"},
			},
		}
		editC1A := auditlog.Entry{
			ID: "e-c1-a", At: t0, Actor: "user", Action: "updated", Command: "transactions.edit",
			Changes: auditlog.Changes{{Table: "transactions", ID: "c1", Before: "h1", After: "ha"}},
		}
		editU2A := auditlog.Entry{
			ID: "e-u2-a", At: t0.Add(time.Second), Actor: "user", Action: "updated", Command: "transactions.edit",
			Changes: auditlog.Changes{{Table: "transactions", ID: "u2", Before: "h1", After: "hu"}},
		}
		editC1B := auditlog.Entry{
			ID: "e-c1-b", At: t0.Add(2 * time.Second), Actor: "user", Action: "updated", Command: "transactions.edit",
			Changes: auditlog.Changes{{Table: "transactions", ID: "c1", Before: "h1", After: "hb"}},
		}

		// Server (A) trimmed oldBatch and edited both c1 and u2; Local (B) kept oldBatch and only edited c1.
		serverRaw, err := synctest.ExportTables(map[string]map[string]json.RawMessage{
			"accounts":     {"chk": mustMarshal(acc)},
			"transactions": {"c1": mustMarshal(c1A), "u2": mustMarshal(u2A)},
			"audit_log":    {editC1A.ID: mustMarshal(editC1A), editU2A.ID: mustMarshal(editU2A)},
		})
		if err != nil {
			t.Fatal(err)
		}
		localRaw, err := synctest.ExportTables(map[string]map[string]json.RawMessage{
			"accounts":     {"chk": mustMarshal(acc)},
			"transactions": {"c1": mustMarshal(c1B), "u2": mustMarshal(u2Base)},
			"audit_log":    {oldBatch.ID: mustMarshal(oldBatch), editC1B.ID: mustMarshal(editC1B)},
		})
		if err != nil {
			t.Fatal(err)
		}
		localPending := []syncengine.RecordChange{
			{Table: "transactions", ID: "c1", Before: mustMarshal(c1Base), After: mustMarshal(c1B)},
			{Table: "audit_log", ID: editC1B.ID, After: mustMarshal(editC1B)},
		}
		mergedRaw, _, err := syncengine.MergeDatasets(localRaw, serverRaw, localPending, []syncengine.RecordKey{{Table: "transactions", ID: "c1"}}, syncengine.PreferLocal)
		if err != nil {
			t.Fatal(err)
		}
		tables, err := synctest.ImportTables(mergedRaw)
		if err != nil {
			t.Fatal(err)
		}
		var gotU2 domain.Transaction
		if err := json.Unmarshal(tables["transactions"]["u2"], &gotU2); err != nil {
			t.Fatal(err)
		}
		if gotU2.Note != "keep-u2" {
			t.Fatalf("TrimmedHistoryDoesNotDropUnrelatedEdit violated: u2 note = %q, want keep-u2", gotU2.Note)
		}
	})

	t.Run("ResendCrossedAutoMerge: CrossedAutoMergeConverges", func(t *testing.T) {
		const viewsKey = "cashflux:saved-txn-views"
		va := `{"va":"{\"id\":\"va\",\"name\":\"A\"}"}`
		vab := `{"va":"{\"id\":\"va\",\"name\":\"A\"}","vb":"{\"id\":\"vb\",\"name\":\"B\"}"}`
		localPending := []syncengine.RecordChange{
			{Table: "settingskv", ID: viewsKey, After: mustMarshal(va)},
		}
		remoteBatches := []syncengine.ChangeBatch{
			{Kind: syncengine.BatchKindRecords, Changes: []syncengine.RecordChange{
				{Table: "settingskv", ID: viewsKey, After: mustMarshal(vab)},
			}},
		}
		rec := syncengine.ReconcileBatches(localPending, false, remoteBatches)
		if rec.HasConflict {
			t.Fatalf("expected disjoint saved views auto-merge, got conflict: %+v", rec.CollidingKeys)
		}
		var sawBoth bool
		for _, c := range rec.ApplyRecords {
			if c.Table == "settingskv" && c.ID == viewsKey && strings.Contains(string(c.After), "va") && strings.Contains(string(c.After), "vb") {
				sawBoth = true
			}
		}
		if !sawBoth {
			t.Fatalf("expected ApplyRecords to bring both va and vb: %+v", rec.ApplyRecords)
		}
	})
}
