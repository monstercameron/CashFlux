// SPDX-License-Identifier: MIT

package workflows_test

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/auditlog"
	"github.com/monstercameron/CashFlux/internal/backendrpc"
	"github.com/monstercameron/CashFlux/internal/bills"
	"github.com/monstercameron/CashFlux/internal/conflictcheckpoint"
	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/store"
	"github.com/monstercameron/CashFlux/internal/syncengine"
	"github.com/monstercameron/CashFlux/internal/syncengine/synctest"
	"github.com/monstercameron/CashFlux/internal/syncstate"
)

// TestSyncMergeModel walks all fifteen guards of formal/workflows/SyncMerge.tla through the real
// syncengine.Engine, syncengine.MergeDatasets, syncengine.PreviewCombine, and ReconcileBatches.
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

	t.Run("SharedHistoryNeverMasksRepeat: RepeatedMovePreservesBudgetSum", func(t *testing.T) {
		mkBudget := func(id string, limit int64) domain.Budget {
			return domain.Budget{
				ID: id, Name: id, CategoryID: id, OwnerID: domain.GroupOwnerID,
				Scope: domain.ScopeShared, Period: domain.PeriodMonthly, Limit: money.New(limit, "USD"),
			}
		}
		// Shared prior history has move 10 (b0->b1) + undo; A repeats move 10 (b0=490, b1=510),
		// B moves 7 (b0=493, b2=507) and combines (PreferLocal).
		oldMove := auditlog.Entry{
			ID: "e-old-move", At: t0, Actor: "user", Action: "updated", Command: "budgets.cover",
			Changes: auditlog.Changes{
				{Table: "budgets", ID: "b0", Before: "h500", After: "h490"},
				{Table: "budgets", ID: "b1", Before: "h500", After: "h510"},
			},
		}
		oldUndo := auditlog.Entry{
			ID: "e-old-undo", At: t0.Add(time.Second), Actor: "user", Action: "undone", Command: "budgets.cover.undo",
			Changes: auditlog.Changes{
				{Table: "budgets", ID: "b0", Before: "h490", After: "h500"},
				{Table: "budgets", ID: "b1", Before: "h510", After: "h500"},
			},
		}
		repeatA := auditlog.Entry{
			ID: "e-repeat-a", At: t0.Add(2 * time.Second), Actor: "user", Action: "updated", Command: "budgets.cover",
			Changes: auditlog.Changes{
				{Table: "budgets", ID: "b0", Before: "h500", After: "h490"},
				{Table: "budgets", ID: "b1", Before: "h500", After: "h510"},
			},
		}
		moveB := auditlog.Entry{
			ID: "e-move-b", At: t0.Add(3 * time.Second), Actor: "user", Action: "updated", Command: "budgets.cover",
			Changes: auditlog.Changes{
				{Table: "budgets", ID: "b0", Before: "h500", After: "h493"},
				{Table: "budgets", ID: "b2", Before: "h500", After: "h507"},
			},
		}

		serverRaw, err := synctest.ExportTables(map[string]map[string]json.RawMessage{
			"budgets": {
				"b0": mustMarshal(mkBudget("b0", 490)),
				"b1": mustMarshal(mkBudget("b1", 510)),
				"b2": mustMarshal(mkBudget("b2", 500)),
			},
			"audit_log": {
				oldMove.ID: mustMarshal(oldMove),
				oldUndo.ID: mustMarshal(oldUndo),
				repeatA.ID: mustMarshal(repeatA),
			},
		})
		if err != nil {
			t.Fatal(err)
		}
		localRaw, err := synctest.ExportTables(map[string]map[string]json.RawMessage{
			"budgets": {
				"b0": mustMarshal(mkBudget("b0", 493)),
				"b1": mustMarshal(mkBudget("b1", 500)),
				"b2": mustMarshal(mkBudget("b2", 507)),
			},
			"audit_log": {
				oldMove.ID: mustMarshal(oldMove),
				oldUndo.ID: mustMarshal(oldUndo),
				moveB.ID:   mustMarshal(moveB),
			},
		})
		if err != nil {
			t.Fatal(err)
		}
		localPending := []syncengine.RecordChange{
			{Table: "budgets", ID: "b0", Before: mustMarshal(mkBudget("b0", 500)), After: mustMarshal(mkBudget("b0", 493))},
			{Table: "budgets", ID: "b2", Before: mustMarshal(mkBudget("b2", 500)), After: mustMarshal(mkBudget("b2", 507))},
			{Table: "audit_log", ID: moveB.ID, After: mustMarshal(moveB)},
		}
		mergedRaw, _, err := syncengine.MergeDatasets(localRaw, serverRaw, localPending, []syncengine.RecordKey{{Table: "budgets", ID: "b0"}}, syncengine.PreferLocal)
		if err != nil {
			t.Fatal(err)
		}
		tables, err := synctest.ImportTables(mergedRaw)
		if err != nil {
			t.Fatal(err)
		}
		var sum int64
		for _, id := range []string{"b0", "b1", "b2"} {
			var b domain.Budget
			if err := json.Unmarshal(tables["budgets"][id], &b); err != nil {
				t.Fatal(err)
			}
			sum += b.Limit.Amount
		}
		if sum != 1500 {
			t.Fatalf("RepeatedMovePreservesBudgetSum violated: sum = %d, want 1500", sum)
		}
	})

	t.Run("CoupleStaleDroppedCommands: StaleThirdDevicePreservesBudgetSum", func(t *testing.T) {
		mkBudget := func(id string, limit int64) domain.Budget {
			return domain.Budget{
				ID: id, Name: id, CategoryID: id, OwnerID: domain.GroupOwnerID,
				Scope: domain.ScopeShared, Period: domain.PeriodMonthly, Limit: money.New(limit, "USD"),
			}
		}
		// B moved 10 (b0->b3) and synced to C; A moved 2 (b1->b3) and dropped B on server;
		// C (still holding B's stale entry) moves 3 (b1->b4) and combines.
		staleB := auditlog.Entry{
			ID: "e-stale-b", At: t0, Actor: "user", Action: "updated", Command: "budgets.cover",
			Changes: auditlog.Changes{
				{Table: "budgets", ID: "b0", Before: "h500", After: "h490"},
				{Table: "budgets", ID: "b3", Before: "h500", After: "h510"},
			},
		}
		moveA := auditlog.Entry{
			ID: "e-move-a", At: t0.Add(time.Second), Actor: "user", Action: "updated", Command: "budgets.cover",
			Changes: auditlog.Changes{
				{Table: "budgets", ID: "b1", Before: "h500", After: "h498"},
				{Table: "budgets", ID: "b3", Before: "h500", After: "h502"},
			},
		}
		moveC := auditlog.Entry{
			ID: "e-move-c", At: t0.Add(2 * time.Second), Actor: "user", Action: "updated", Command: "budgets.cover",
			Changes: auditlog.Changes{
				{Table: "budgets", ID: "b1", Before: "h500", After: "h497"},
				{Table: "budgets", ID: "b4", Before: "h500", After: "h503"},
			},
		}
		serverRaw, err := synctest.ExportTables(map[string]map[string]json.RawMessage{
			"budgets": {
				"b0": mustMarshal(mkBudget("b0", 500)),
				"b1": mustMarshal(mkBudget("b1", 498)),
				"b3": mustMarshal(mkBudget("b3", 502)),
				"b4": mustMarshal(mkBudget("b4", 500)),
			},
			"audit_log": {moveA.ID: mustMarshal(moveA)},
		})
		if err != nil {
			t.Fatal(err)
		}
		localRaw, err := synctest.ExportTables(map[string]map[string]json.RawMessage{
			"budgets": {
				"b0": mustMarshal(mkBudget("b0", 490)),
				"b1": mustMarshal(mkBudget("b1", 497)),
				"b3": mustMarshal(mkBudget("b3", 510)),
				"b4": mustMarshal(mkBudget("b4", 503)),
			},
			"audit_log": {staleB.ID: mustMarshal(staleB), moveC.ID: mustMarshal(moveC)},
		})
		if err != nil {
			t.Fatal(err)
		}
		localPending := []syncengine.RecordChange{
			{Table: "budgets", ID: "b1", Before: mustMarshal(mkBudget("b1", 500)), After: mustMarshal(mkBudget("b1", 497))},
			{Table: "budgets", ID: "b4", Before: mustMarshal(mkBudget("b4", 500)), After: mustMarshal(mkBudget("b4", 503))},
			{Table: "audit_log", ID: moveC.ID, After: mustMarshal(moveC)},
		}
		mergedRaw, _, err := syncengine.MergeDatasets(localRaw, serverRaw, localPending, []syncengine.RecordKey{{Table: "budgets", ID: "b1"}}, syncengine.PreferLocal)
		if err != nil {
			t.Fatal(err)
		}
		tables, err := synctest.ImportTables(mergedRaw)
		if err != nil {
			t.Fatal(err)
		}
		var sum int64
		for _, id := range []string{"b0", "b1", "b3", "b4"} {
			var b domain.Budget
			if err := json.Unmarshal(tables["budgets"][id], &b); err != nil {
				t.Fatal(err)
			}
			sum += b.Limit.Amount
		}
		if sum != 2000 {
			t.Fatalf("StaleThirdDevicePreservesBudgetSum violated: sum = %d, want 2000", sum)
		}
	})

	t.Run("DeltaRollbackInJoinedList: JoinedListPaidMarksMatchPayments", func(t *testing.T) {
		due0 := time.Date(2026, 5, 1, 0, 0, 0, 0, time.UTC)
		due1 := time.Date(2026, 5, 2, 0, 0, 0, 0, time.UTC)
		due2 := time.Date(2026, 5, 3, 0, 0, 0, 0, time.UTC)
		acc := domain.Account{
			ID: "chk", Name: "Checking", Class: domain.ClassAsset, Type: domain.TypeChecking,
			Currency: "USD", OpeningBalance: money.New(100000, "USD"),
		}
		r2Base := domain.Recurring{ID: "r2", Label: "Rent", Amount: money.New(150000, "USD"), Cadence: domain.CadenceMonthly, NextDue: due2, AccountID: "chk"}
		r2Renamed := r2Base
		r2Renamed.Label = "Rent C"

		paidR1, _ := bills.MarkPaid("", bills.RecurringBill("r1"), due1, t0)
		paidR2, _ := bills.MarkPaid("", bills.RecurringBill("r2"), due2, t0.Add(time.Second))
		paidR1R0, _ := bills.MarkPaid(paidR1, bills.RecurringBill("r0"), due0, t0.Add(2*time.Second))
		paidAll, _ := bills.MarkPaid(paidR1R0, bills.RecurringBill("r2"), due2, t0.Add(time.Second))

		tx0 := domain.Transaction{ID: "tx-r0", AccountID: "chk", Date: due0, Amount: money.New(-10000, "USD"), Payee: "R0"}
		tx1 := domain.Transaction{ID: "tx-r1", AccountID: "chk", Date: due1, Amount: money.New(-10000, "USD"), Payee: "R1"}
		tx2 := domain.Transaction{ID: "tx-r2", AccountID: "chk", Date: due2, Amount: money.New(-150000, "USD"), Payee: "R2"}

		plainCheck := func(raw json.RawMessage) string {
			compact, _ := json.Marshal(raw)
			sum := sha256.Sum256(compact)
			return base64.RawURLEncoding.EncodeToString(sum[:9])
		}
		// Entry for B paying r2 was an Added() change (only r2 in its list at the time);
		// A's later r0 payment had Before=paidR1, After=paidR1R0 (without r2!).
		payR2 := auditlog.Entry{
			ID: "e-pay-r2", At: t0.Add(time.Second), Actor: "user", Action: "added", Command: "recurring.pay",
			Changes: auditlog.Changes{
				{Table: "transactions", ID: "tx-r2", After: "h-tx2"},
				{Table: "recurring", ID: "r2", Before: "h-r2-0", After: "h-r2-1"},
				{Table: "appkv", ID: bills.PaidKey, After: plainCheck(mustMarshal(paidR2))},
			},
		}
		payR0 := auditlog.Entry{
			ID: "e-pay-r0", At: t0.Add(2 * time.Second), Actor: "user", Action: "added", Command: "recurring.pay",
			Changes: auditlog.Changes{
				{Table: "transactions", ID: "tx-r0", After: "h-tx0"},
				{Table: "appkv", ID: bills.PaidKey, Before: "h-r1", After: "h-r1r0",
					Fields: []auditlog.FieldValues{{Key: "", Before: mustMarshal(paidR1), After: mustMarshal(paidR1R0)}}},
			},
		}
		renameR2 := auditlog.Entry{
			ID: "e-rename-r2", At: t0.Add(3 * time.Second), Actor: "user", Action: "updated", Command: "recurring.edit",
			Changes: auditlog.Changes{{Table: "recurring", ID: "r2", Before: "h-r2-0", After: "h-r2-c"}},
		}

		serverRaw, err := synctest.ExportTables(map[string]map[string]json.RawMessage{
			"accounts":     {"chk": mustMarshal(acc)},
			"recurring":    {"r2": mustMarshal(r2Base)},
			"transactions": {"tx-r0": mustMarshal(tx0), "tx-r1": mustMarshal(tx1), "tx-r2": mustMarshal(tx2)},
			"appkv":        {bills.PaidKey: mustMarshal(paidAll)},
			"audit_log":    {payR2.ID: mustMarshal(payR2), payR0.ID: mustMarshal(payR0)},
		})
		if err != nil {
			t.Fatal(err)
		}
		localRaw, err := synctest.ExportTables(map[string]map[string]json.RawMessage{
			"accounts":     {"chk": mustMarshal(acc)},
			"recurring":    {"r2": mustMarshal(r2Renamed)},
			"transactions": {"tx-r1": mustMarshal(tx1)},
			"appkv":        {bills.PaidKey: mustMarshal(paidR1)},
			"audit_log":    {renameR2.ID: mustMarshal(renameR2)},
		})
		if err != nil {
			t.Fatal(err)
		}
		localPending := []syncengine.RecordChange{
			{Table: "recurring", ID: "r2", Before: mustMarshal(r2Base), After: mustMarshal(r2Renamed)},
			{Table: "audit_log", ID: renameR2.ID, After: mustMarshal(renameR2)},
		}
		mergedRaw, _, err := syncengine.MergeDatasets(localRaw, serverRaw, localPending, []syncengine.RecordKey{{Table: "recurring", ID: "r2"}}, syncengine.PreferLocal)
		if err != nil {
			t.Fatal(err)
		}
		tables, err := synctest.ImportTables(mergedRaw)
		if err != nil {
			t.Fatal(err)
		}
		_, hasR2Tx := tables["transactions"]["tx-r2"]
		var mergedPaid string
		if raw := tables["appkv"][bills.PaidKey]; len(raw) > 0 {
			_ = json.Unmarshal(raw, &mergedPaid)
		}
		isPaid, err := bills.IsPaid(mergedPaid)
		if err != nil {
			t.Fatal(err)
		}
		if hasR2Tx || isPaid(bills.RecurringBill("r2"), due2) {
			t.Fatalf("JoinedListPaidMarksMatchPayments violated: hasR2Tx=%v paidR2=%v (%s)", hasR2Tx, isPaid(bills.RecurringBill("r2"), due2), mergedPaid)
		}
		if !isPaid(bills.RecurringBill("r0"), due0) || !isPaid(bills.RecurringBill("r1"), due1) {
			t.Fatalf("unrelated marks lost: %s", mergedPaid)
		}
	})

	t.Run("CarryPendingAcrossRenewal: PendingNotForgotten", func(t *testing.T) {
		chk := domain.Account{ID: "chk", Name: "Checking", Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "USD"}
		spare := domain.Account{ID: "spare", Name: "Spare", Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "USD"}
		pacc := domain.Transaction{ID: "pacc", AccountID: "spare", Date: t0, Amount: money.New(-500, "USD"), Payee: "Late Use"}
		removeSpare := auditlog.Entry{
			ID: "e-rem-spare", At: t0, Actor: "user", Action: "deleted", Command: "accounts.remove",
			Changes: auditlog.Changes{{Table: "accounts", ID: "spare", Before: "h-sp0"}},
		}
		addPacc := auditlog.Entry{
			ID: "e-add-pacc", At: t0.Add(time.Second), Actor: "user", Action: "added", Command: "transactions.add",
			Changes: auditlog.Changes{{Table: "transactions", ID: "pacc", After: "h-pacc"}},
		}
		serverRaw, err := synctest.ExportTables(map[string]map[string]json.RawMessage{
			"accounts":  {"chk": mustMarshal(chk)},
			"audit_log": {removeSpare.ID: mustMarshal(removeSpare)},
		})
		if err != nil {
			t.Fatal(err)
		}
		localRaw, err := synctest.ExportTables(map[string]map[string]json.RawMessage{
			"accounts":     {"chk": mustMarshal(chk), "spare": mustMarshal(spare)},
			"transactions": {"pacc": mustMarshal(pacc)},
			"audit_log":    {addPacc.ID: mustMarshal(addPacc)},
		})
		if err != nil {
			t.Fatal(err)
		}
		pending := []syncengine.RecordChange{
			{Table: "transactions", ID: "pacc", After: mustMarshal(pacc)},
			{Table: "audit_log", ID: addPacc.ID, After: mustMarshal(addPacc)},
		}
		mergedRaw, _, err := syncengine.MergeDatasets(localRaw, serverRaw, pending, nil, syncengine.PreferLocal)
		if err != nil {
			t.Fatal(err)
		}
		tables, err := synctest.ImportTables(mergedRaw)
		if err != nil {
			t.Fatal(err)
		}
		if _, ok := tables["accounts"]["spare"]; !ok {
			t.Fatalf("PendingNotForgotten violated: used account spare was dropped while pacc remained")
		}
	})

	t.Run("ProtectUsedAccountWholeCopy: UsedAccountProtectedWholeCopy", func(t *testing.T) {
		chk := domain.Account{ID: "chk", Name: "Checking", Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "USD"}
		spare := domain.Account{ID: "spare", Name: "Spare", Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "USD"}
		pacc := domain.Transaction{ID: "pacc", AccountID: "spare", Date: t0, Amount: money.New(-500, "USD"), Payee: "Late Use"}
		serverRaw, err := synctest.ExportTables(map[string]map[string]json.RawMessage{
			"accounts": {"chk": mustMarshal(chk)},
		})
		if err != nil {
			t.Fatal(err)
		}
		localRaw, err := synctest.ExportTables(map[string]map[string]json.RawMessage{
			"accounts":     {"chk": mustMarshal(chk), "spare": mustMarshal(spare)},
			"transactions": {"pacc": mustMarshal(pacc)},
		})
		if err != nil {
			t.Fatal(err)
		}
		// Whole-copy merge (pending == nil) must still keep spare because pacc references it.
		for _, pref := range []syncengine.MergePreference{syncengine.PreferLocal, syncengine.PreferServer} {
			mergedRaw, _, err := syncengine.MergeDatasets(localRaw, serverRaw, nil, nil, pref)
			if err != nil {
				t.Fatalf("%s: %v", pref, err)
			}
			tables, err := synctest.ImportTables(mergedRaw)
			if err != nil {
				t.Fatal(err)
			}
			if _, hasTx := tables["transactions"]["pacc"]; hasTx {
				if _, hasAcct := tables["accounts"]["spare"]; !hasAcct {
					t.Fatalf("%s: UsedAccountProtectedWholeCopy violated: pacc survived without spare", pref)
				}
			}
		}
	})

	t.Run("NeverDropUnrecoverable: UnrecoverableNotDropped", func(t *testing.T) {
		chk := domain.Account{ID: "chk", Name: "Checking", Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "USD"}
		txBase := domain.Transaction{ID: "tx1", AccountID: "chk", Date: t0, Amount: money.New(-1000, "USD"), Payee: "Shop"}
		txServer := txBase
		txServer.Note = "pruned-on-server"
		txLocal := txBase
		txLocal.Note = "recoverable-on-local"

		serverPruned := auditlog.Entry{
			ID: "e-srv-pruned", At: t0.AddDate(0, -4, 0), Actor: "user", Action: "updated", Command: "transactions.edit",
			Changes: auditlog.Changes{{Table: "transactions", ID: "tx1", Before: "h0", After: "hs"}},
			Dropped: true,
		}
		localFull := auditlog.Entry{
			ID: "e-loc-full", At: t0, Actor: "user", Action: "updated", Command: "transactions.edit",
			Changes: auditlog.Changes{{Table: "transactions", ID: "tx1", Before: "h0", After: "hl",
				Fields: []auditlog.FieldValues{{Key: "note", Before: mustMarshal(""), After: mustMarshal("recoverable-on-local")}}}},
		}
		serverRaw, err := synctest.ExportTables(map[string]map[string]json.RawMessage{
			"accounts":     {"chk": mustMarshal(chk)},
			"transactions": {"tx1": mustMarshal(txServer)},
			"audit_log":    {serverPruned.ID: mustMarshal(serverPruned)},
		})
		if err != nil {
			t.Fatal(err)
		}
		localRaw, err := synctest.ExportTables(map[string]map[string]json.RawMessage{
			"accounts":     {"chk": mustMarshal(chk)},
			"transactions": {"tx1": mustMarshal(txLocal)},
			"audit_log":    {localFull.ID: mustMarshal(localFull)},
		})
		if err != nil {
			t.Fatal(err)
		}
		localPending := []syncengine.RecordChange{
			{Table: "transactions", ID: "tx1", Before: mustMarshal(txBase), After: mustMarshal(txLocal)},
			{Table: "audit_log", ID: localFull.ID, After: mustMarshal(localFull)},
		}
		mergedRaw, summary, err := syncengine.MergeDatasets(localRaw, serverRaw, localPending, []syncengine.RecordKey{{Table: "transactions", ID: "tx1"}}, syncengine.PreferLocal)
		if err != nil {
			t.Fatal(err)
		}
		tables, err := synctest.ImportTables(mergedRaw)
		if err != nil {
			t.Fatal(err)
		}
		var got domain.Transaction
		if err := json.Unmarshal(tables["transactions"]["tx1"], &got); err != nil {
			t.Fatal(err)
		}
		if got.Note != "pruned-on-server" {
			t.Fatalf("UnrecoverableNotDropped violated: got note=%q, want pruned-on-server (recoverable local must yield)", got.Note)
		}
		if len(summary.Dropped) != 1 || summary.Dropped[0].ID != localFull.ID {
			t.Fatalf("expected recoverable local entry dropped, got %+v", summary.Dropped)
		}
	})

	t.Run("CheckDropListBeforeCombine: DroppedMatchesShown", func(t *testing.T) {
		chk := domain.Account{ID: "chk", Name: "Checking", Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "USD"}
		tx1 := domain.Transaction{ID: "tx1", AccountID: "chk", Date: t0, Amount: money.New(-1000, "USD"), Payee: "Shop 1"}
		tx2 := domain.Transaction{ID: "tx2", AccountID: "chk", Date: t0, Amount: money.New(-2000, "USD"), Payee: "Shop 2"}
		tx1A, tx1B := tx1, tx1
		tx1A.Note, tx1B.Note = "a1", "b1"
		tx2A, tx2B := tx2, tx2
		tx2A.Note, tx2B.Note = "a2", "b2"

		e1A := auditlog.Entry{ID: "e1a", At: t0, Actor: "user", Action: "updated", Command: "transactions.edit",
			Changes: auditlog.Changes{{Table: "transactions", ID: "tx1", Before: "h1", After: "h1a"}}}
		e2A := auditlog.Entry{ID: "e2a", At: t0.Add(time.Second), Actor: "user", Action: "updated", Command: "transactions.edit",
			Changes: auditlog.Changes{{Table: "transactions", ID: "tx2", Before: "h2", After: "h2a"}}}
		e1B := auditlog.Entry{ID: "e1b", At: t0, Actor: "user", Action: "updated", Command: "transactions.edit",
			Changes: auditlog.Changes{{Table: "transactions", ID: "tx1", Before: "h1", After: "h1b"}}}
		e2B := auditlog.Entry{ID: "e2b", At: t0.Add(time.Second), Actor: "user", Action: "updated", Command: "transactions.edit",
			Changes: auditlog.Changes{{Table: "transactions", ID: "tx2", Before: "h2", After: "h2b"}}}

		localRaw, _ := synctest.ExportTables(map[string]map[string]json.RawMessage{
			"accounts":     {"chk": mustMarshal(chk)},
			"transactions": {"tx1": mustMarshal(tx1B), "tx2": mustMarshal(tx2B)},
			"audit_log":    {e1B.ID: mustMarshal(e1B), e2B.ID: mustMarshal(e2B)},
		})
		server1Raw, _ := synctest.ExportTables(map[string]map[string]json.RawMessage{
			"accounts":     {"chk": mustMarshal(chk)},
			"transactions": {"tx1": mustMarshal(tx1A), "tx2": mustMarshal(tx2)},
			"audit_log":    {e1A.ID: mustMarshal(e1A)},
		})
		server2Raw, _ := synctest.ExportTables(map[string]map[string]json.RawMessage{
			"accounts":     {"chk": mustMarshal(chk)},
			"transactions": {"tx1": mustMarshal(tx1A), "tx2": mustMarshal(tx2A)},
			"audit_log":    {e1A.ID: mustMarshal(e1A), e2A.ID: mustMarshal(e2A)},
		})
		pending := []syncengine.RecordChange{
			{Table: "transactions", ID: "tx1", Before: mustMarshal(tx1), After: mustMarshal(tx1B)},
			{Table: "transactions", ID: "tx2", Before: mustMarshal(tx2), After: mustMarshal(tx2B)},
			{Table: "audit_log", ID: e1B.ID, After: mustMarshal(e1B)},
			{Table: "audit_log", ID: e2B.ID, After: mustMarshal(e2B)},
		}
		shown, err := syncengine.PreviewCombine(localRaw, server1Raw, pending, []syncengine.RecordKey{{Table: "transactions", ID: "tx1"}}, syncengine.PreferLocal)
		if err != nil {
			t.Fatal(err)
		}
		renewed, err := syncengine.PreviewCombine(localRaw, server2Raw, pending, []syncengine.RecordKey{{Table: "transactions", ID: "tx1"}, {Table: "transactions", ID: "tx2"}}, syncengine.PreferLocal)
		if err != nil {
			t.Fatal(err)
		}
		if len(shown.Dropped) != 1 || len(renewed.Dropped) != 2 {
			t.Fatalf("DroppedMatchesShown preview check: shown=%d renewed=%d, want 1 and 2", len(shown.Dropped), len(renewed.Dropped))
		}
		_, summary, err := syncengine.MergeDatasets(localRaw, server2Raw, pending, []syncengine.RecordKey{{Table: "transactions", ID: "tx1"}, {Table: "transactions", ID: "tx2"}}, syncengine.PreferLocal)
		if err != nil {
			t.Fatal(err)
		}
		if len(summary.Dropped) != len(renewed.Dropped) {
			t.Fatalf("DroppedMatchesShown violated: merged dropped %d != renewed preview %d", len(summary.Dropped), len(renewed.Dropped))
		}
	})

	t.Run("DestructiveSnapshotIsConflict: DestructiveSnapshotBecomesConflict", func(t *testing.T) {
		ctx := context.Background()
		chk := domain.Account{ID: "chk", Name: "Checking", Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "USD"}
		txs := map[string]json.RawMessage{}
		for i := range 25 {
			id := fmt.Sprintf("tx%02d", i)
			txs[id] = mustMarshal(domain.Transaction{ID: id, AccountID: "chk", Date: t0, Amount: money.New(-1000, "USD"), Payee: "Shop"})
		}
		richRaw, err := synctest.ExportTables(map[string]map[string]json.RawMessage{
			"accounts":     {"chk": mustMarshal(chk)},
			"transactions": txs,
		})
		if err != nil {
			t.Fatal(err)
		}
		wipedRaw, err := synctest.ExportTables(map[string]map[string]json.RawMessage{
			"accounts": {"chk": mustMarshal(chk)},
		})
		if err != nil {
			t.Fatal(err)
		}
		transport := newModelTransport()
		transport.appendSnapshot(t, "seed", richRaw)
		transport.appendSnapshot(t, "other", wipedRaw)
		local := newModelLocal(t, richRaw)
		state := newModelState()
		scope := conflictcheckpoint.Scope{ServerID: "srv", AccountID: "acct", WorkspaceID: "ws1"}
		_ = state.SaveCursor(syncengine.WorkspaceCursor{
			ServerID: scope.ServerID, AccountID: scope.AccountID, WorkspaceID: scope.WorkspaceID,
			AppliedSeq: 1, SnapshotSeq: 1,
		})
		eng, err := syncengine.New(syncengine.Config{
			Scope: scope, DeviceID: "dev-a", Now: func() time.Time { return t0 },
		}, transport, modelPlainCipher{}, local, state)
		if err != nil {
			t.Fatal(err)
		}
		if err := eng.SyncOnce(ctx); err != nil {
			t.Fatalf("DestructiveSnapshotBecomesConflict violated: got repeating error %v instead of conflict", err)
		}
		if st := eng.Status(); st.Phase != syncstate.PhaseConflict || st.ConflictID == "" {
			t.Fatalf("DestructiveSnapshotBecomesConflict violated: status = %+v, want conflict", st)
		}
	})

	t.Run("RenewConflictOnArrival: OpenConflictRenewedOnArrival", func(t *testing.T) {
		ctx := context.Background()
		chk := domain.Account{ID: "chk", Name: "Checking", Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "USD"}
		tx1 := domain.Transaction{ID: "tx1", AccountID: "chk", Date: t0, Amount: money.New(-1000, "USD"), Payee: "Shop 1"}
		tx2 := domain.Transaction{ID: "tx2", AccountID: "chk", Date: t0, Amount: money.New(-2000, "USD"), Payee: "Shop 2"}
		baseRaw, _ := synctest.ExportTables(map[string]map[string]json.RawMessage{
			"accounts":     {"chk": mustMarshal(chk)},
			"transactions": {"tx1": mustMarshal(tx1), "tx2": mustMarshal(tx2)},
		})
		tx1A, tx1B := tx1, tx1
		tx1A.Note, tx1B.Note = "srv1", "loc1"
		tx2A, tx2B := tx2, tx2
		tx2A.Note, tx2B.Note = "srv2", "loc2"
		localRaw, _ := synctest.ExportTables(map[string]map[string]json.RawMessage{
			"accounts":     {"chk": mustMarshal(chk)},
			"transactions": {"tx1": mustMarshal(tx1B), "tx2": mustMarshal(tx2B)},
		})
		transport := newModelTransport()
		transport.appendSnapshot(t, "seed", baseRaw)
		transport.appendRecords(t, "other", []store.RecordChange{{Table: "transactions", ID: "tx1", Before: mustMarshal(tx1), After: mustMarshal(tx1A)}})

		local := newModelLocal(t, localRaw)
		state := newModelState()
		scope := conflictcheckpoint.Scope{ServerID: "srv", AccountID: "acct", WorkspaceID: "ws1"}
		_ = state.SaveCursor(syncengine.WorkspaceCursor{
			ServerID: scope.ServerID, AccountID: scope.AccountID, WorkspaceID: scope.WorkspaceID,
			AppliedSeq: 1, SnapshotSeq: 1,
		})
		eng, err := syncengine.New(syncengine.Config{
			Scope: scope, DeviceID: "dev-a", Now: func() time.Time { return t0 },
		}, transport, modelPlainCipher{}, local, state)
		if err != nil {
			t.Fatal(err)
		}
		if err := eng.EnqueueRecords("c1", []store.RecordChange{
			{Table: "transactions", ID: "tx1", Before: mustMarshal(tx1), After: mustMarshal(tx1B)},
			{Table: "transactions", ID: "tx2", Before: mustMarshal(tx2), After: mustMarshal(tx2B)},
		}); err != nil {
			t.Fatal(err)
		}
		if err := eng.SyncOnce(ctx); err != nil {
			t.Fatal(err)
		}
		c1, _ := state.LoadConflict(scope)
		if c1 == nil || c1.ServerHeadSeq != 2 {
			t.Fatalf("expected conflict at seq 2, got %+v", c1)
		}
		// Another server batch arrives while conflict is open; syncing must renew ServerHeadSeq to 3.
		transport.appendRecords(t, "other", []store.RecordChange{{Table: "transactions", ID: "tx2", Before: mustMarshal(tx2), After: mustMarshal(tx2A)}})
		if err := eng.SyncOnce(ctx); err != nil {
			t.Fatal(err)
		}
		c2, _ := state.LoadConflict(scope)
		if c2 == nil || c2.ServerHeadSeq != 3 {
			t.Fatalf("OpenConflictRenewedOnArrival violated: ServerHeadSeq = %v, want 3", c2)
		}
	})

	t.Run("NeverPairUndoneWithLive: UndoneNeverPairedWithLive", func(t *testing.T) {
		chk := domain.Account{ID: "chk", Name: "Checking", Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "USD"}
		txBase := domain.Transaction{ID: "tx1", AccountID: "chk", Date: t0, Amount: money.New(-1000, "USD"), Payee: "Shop"}
		txEdit := txBase
		txEdit.Note = "same"

		// Local did the edit and then undid it; server did the same edit and kept it live.
		eLoc := auditlog.Entry{
			ID: "e-loc", At: t0, Actor: "user", Action: "updated", Command: "transactions.edit",
			Changes: auditlog.Changes{{Table: "transactions", ID: "tx1", Before: "h0", After: "h1",
				Fields: []auditlog.FieldValues{{Key: "note", Before: mustMarshal(""), After: mustMarshal("same")}}}},
		}
		uLoc := auditlog.Entry{
			ID: "u-loc", At: t0.Add(time.Second), Actor: "user", Action: auditlog.ActionUndone, Command: "transactions.edit",
			Undoes: []string{eLoc.ID},
			Changes: auditlog.Changes{{Table: "transactions", ID: "tx1", Before: "h1", After: "h0",
				Fields: []auditlog.FieldValues{{Key: "note", Before: mustMarshal("same"), After: mustMarshal("")}}}},
		}
		eSrv := auditlog.Entry{
			ID: "e-srv", At: t0.Add(2 * time.Second), Actor: "user", Action: "updated", Command: "transactions.edit",
			Changes: auditlog.Changes{{Table: "transactions", ID: "tx1", Before: "h0", After: "h1",
				Fields: []auditlog.FieldValues{{Key: "note", Before: mustMarshal(""), After: mustMarshal("same")}}}},
		}
		localRaw, _ := synctest.ExportTables(map[string]map[string]json.RawMessage{
			"accounts":     {"chk": mustMarshal(chk)},
			"transactions": {"tx1": mustMarshal(txBase)},
			"audit_log":    {eLoc.ID: mustMarshal(eLoc), uLoc.ID: mustMarshal(uLoc)},
		})
		serverRaw, _ := synctest.ExportTables(map[string]map[string]json.RawMessage{
			"accounts":     {"chk": mustMarshal(chk)},
			"transactions": {"tx1": mustMarshal(txEdit)},
			"audit_log":    {eSrv.ID: mustMarshal(eSrv)},
		})
		pending := []syncengine.RecordChange{
			{Table: "transactions", ID: "tx1", Before: mustMarshal(txBase), After: mustMarshal(txBase)},
			{Table: "audit_log", ID: eLoc.ID, After: mustMarshal(eLoc)},
			{Table: "audit_log", ID: uLoc.ID, After: mustMarshal(uLoc)},
		}
		mergedRaw, _, err := syncengine.MergeDatasets(localRaw, serverRaw, pending, []syncengine.RecordKey{{Table: "transactions", ID: "tx1"}}, syncengine.PreferLocal)
		if err != nil {
			t.Fatal(err)
		}
		tables, err := synctest.ImportTables(mergedRaw)
		if err != nil {
			t.Fatal(err)
		}
		_, hasELoc := tables["audit_log"][eLoc.ID]
		_, hasULoc := tables["audit_log"][uLoc.ID]
		if hasULoc && !hasELoc {
			t.Fatalf("UndoneNeverPairedWithLive violated: undo %s was orphaned without its target %s", uLoc.ID, eLoc.ID)
		}
	})

	t.Run("BillsWaitForOpeningSync: BillsWaitUntilSyncSettles", func(t *testing.T) {
		// Opening sync brings in a bill payment already posted on another device; identical bill
		// postings whose paid marks differ only in timestamp must auto-merge with zero drops.
		due := time.Date(2026, 5, 1, 0, 0, 0, 0, time.UTC)
		chk := domain.Account{ID: "chk", Name: "Checking", Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "USD"}
		tx := domain.Transaction{ID: "bill-tx-1", AccountID: "chk", Date: due, Amount: money.New(-5000, "USD"), Payee: "Rent"}
		paidA, _ := bills.MarkPaid("", bills.RecurringBill("r0"), due, t0)
		paidB, _ := bills.MarkPaid("", bills.RecurringBill("r0"), due, t0.Add(3*time.Second))
		eA := auditlog.Entry{
			ID: "e-post-a", At: t0, Actor: "system", Action: "added", Command: "recurring.postDue",
			Changes: auditlog.Changes{
				{Table: "transactions", ID: "bill-tx-1", After: "h-tx"},
				{Table: "appkv", ID: bills.PaidKey, Before: "", After: "h-paid-a",
					Fields: []auditlog.FieldValues{{Before: mustMarshal(""), After: mustMarshal(paidA)}}},
			},
		}
		eB := auditlog.Entry{
			ID: "e-post-b", At: t0.Add(3 * time.Second), Actor: "system", Action: "added", Command: "recurring.postDue",
			Changes: auditlog.Changes{
				{Table: "transactions", ID: "bill-tx-1", After: "h-tx"},
				{Table: "appkv", ID: bills.PaidKey, Before: "", After: "h-paid-b",
					Fields: []auditlog.FieldValues{{Before: mustMarshal(""), After: mustMarshal(paidB)}}},
			},
		}
		localRaw, _ := synctest.ExportTables(map[string]map[string]json.RawMessage{
			"accounts":     {"chk": mustMarshal(chk)},
			"transactions": {"bill-tx-1": mustMarshal(tx)},
			"appkv":        {bills.PaidKey: mustMarshal(paidA)},
			"audit_log":    {eA.ID: mustMarshal(eA)},
		})
		serverRaw, _ := synctest.ExportTables(map[string]map[string]json.RawMessage{
			"accounts":     {"chk": mustMarshal(chk)},
			"transactions": {"bill-tx-1": mustMarshal(tx)},
			"appkv":        {bills.PaidKey: mustMarshal(paidB)},
			"audit_log":    {eB.ID: mustMarshal(eB)},
		})
		pending := []syncengine.RecordChange{
			{Table: "transactions", ID: "bill-tx-1", After: mustMarshal(tx)},
			{Table: "appkv", ID: bills.PaidKey, After: mustMarshal(paidA)},
			{Table: "audit_log", ID: eA.ID, After: mustMarshal(eA)},
		}
		preview, err := syncengine.PreviewCombine(localRaw, serverRaw, pending, []syncengine.RecordKey{{Table: "transactions", ID: "bill-tx-1"}}, syncengine.PreferLocal)
		if err != nil {
			t.Fatal(err)
		}
		if len(preview.Dropped) != 0 {
			t.Fatalf("BillsWaitUntilSyncSettles violated: identical bill postings dropped %+v", preview.Dropped)
		}
	})
}

type modelPlainCipher struct{}

func (modelPlainCipher) Ready() error                                     { return nil }
func (modelPlainCipher) Encrypt(_ context.Context, p []byte) ([]byte, error) { return slices.Clone(p), nil }
func (modelPlainCipher) Decrypt(_ context.Context, c []byte) ([]byte, error) { return slices.Clone(c), nil }

type modelTransport struct {
	changes  []backendrpc.BlobChange
	snapshot []byte
	snapSeq  int64
}

func newModelTransport() *modelTransport { return &modelTransport{} }

func (m *modelTransport) appendBatch(t *testing.T, device string, batch syncengine.ChangeBatch) {
	t.Helper()
	seq := int64(len(m.changes) + 1)
	batch.Version = 1
	batch.ChangeID = fmt.Sprintf("chg-%d", seq)
	batch.WorkspaceID = "ws1"
	batch.DeviceID = device
	raw, err := json.Marshal(batch)
	if err != nil {
		t.Fatal(err)
	}
	m.changes = append(m.changes, backendrpc.BlobChange{
		Seq: seq, ChangeID: batch.ChangeID, DeviceID: device, Blob: raw,
	})
}

func (m *modelTransport) appendSnapshot(t *testing.T, device string, snap []byte) {
	t.Helper()
	m.appendBatch(t, device, syncengine.ChangeBatch{Kind: syncengine.BatchKindSnapshot, SnapshotJSON: snap})
	m.snapshot = slices.Clone(snap)
	m.snapSeq = int64(len(m.changes))
}

func (m *modelTransport) appendRecords(t *testing.T, device string, recs []store.RecordChange) {
	t.Helper()
	m.appendBatch(t, device, syncengine.ChangeBatch{Kind: syncengine.BatchKindRecords, Changes: recs})
}

func (m *modelTransport) AppendChanges(_ context.Context, req backendrpc.AppendChangesRequest) (backendrpc.AppendChangesResponse, error) {
	if req.ExpectedHead != nil && *req.ExpectedHead != int64(len(m.changes)) {
		return backendrpc.AppendChangesResponse{Stale: true}, nil
	}
	seqs := make([]int64, len(req.Changes))
	for i, ch := range req.Changes {
		seq := int64(len(m.changes) + 1)
		m.changes = append(m.changes, backendrpc.BlobChange{
			Seq: seq, ChangeID: ch.ChangeID, DeviceID: ch.DeviceID, Blob: slices.Clone(ch.Blob),
		})
		seqs[i] = seq
	}
	return backendrpc.AppendChangesResponse{Seqs: seqs, Head: int64(len(m.changes))}, nil
}

func (m *modelTransport) ListChanges(_ context.Context, req backendrpc.ListChangesRequest) (backendrpc.ListChangesResponse, error) {
	var out []backendrpc.BlobChange
	for _, ch := range m.changes {
		if ch.Seq > req.Since {
			out = append(out, ch)
		}
	}
	return backendrpc.ListChangesResponse{Changes: out, Head: int64(len(m.changes))}, nil
}

func (m *modelTransport) PutSnapshot(_ context.Context, req backendrpc.PutSnapshotRequest) (backendrpc.PutSnapshotResponse, error) {
	m.snapshot = slices.Clone(req.Blob)
	m.snapSeq = req.CoversSeq
	return backendrpc.PutSnapshotResponse{Accepted: true}, nil
}

func (m *modelTransport) GetSnapshot(_ context.Context, _ backendrpc.GetSnapshotRequest) (backendrpc.GetSnapshotResponse, error) {
	if len(m.snapshot) == 0 {
		return backendrpc.GetSnapshotResponse{}, nil
	}
	return backendrpc.GetSnapshotResponse{Found: true, CoversSeq: m.snapSeq, Blob: slices.Clone(m.snapshot)}, nil
}

type modelLocal struct {
	db *store.SQLiteStore
}

func newModelLocal(t *testing.T, raw []byte) *modelLocal {
	t.Helper()
	db, err := store.NewMemory()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	ds, err := store.Import(raw)
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Load(ds); err != nil {
		t.Fatal(err)
	}
	return &modelLocal{db: db}
}

func (l *modelLocal) ExportRedactedJSON() ([]byte, error) {
	ds, err := l.db.Snapshot()
	if err != nil {
		return nil, err
	}
	return store.Export(ds)
}

func (l *modelLocal) ApplyRemoteChanges(changes []store.RecordChange, units currency.Units) error {
	return l.db.ReplayFrom(changes, units)
}

func (l *modelLocal) Units() (currency.Units, error) {
	ds, err := l.db.Snapshot()
	if err != nil {
		return nil, err
	}
	return ds.Settings.TwoDecimals, nil
}

func (l *modelLocal) ApplyRemoteSnapshot(snapshotJSON []byte) error {
	ds, err := store.Import(snapshotJSON)
	if err != nil {
		return err
	}
	return l.db.Load(ds)
}

type modelState struct {
	cursors   map[conflictcheckpoint.Scope]syncengine.WorkspaceCursor
	outbox    []syncengine.OutboxEntry
	conflicts map[conflictcheckpoint.Scope]syncengine.StoredConflict
}

func newModelState() *modelState {
	return &modelState{
		cursors:   map[conflictcheckpoint.Scope]syncengine.WorkspaceCursor{},
		conflicts: map[conflictcheckpoint.Scope]syncengine.StoredConflict{},
	}
}

func (s *modelState) LoadCursor(scope conflictcheckpoint.Scope) (syncengine.WorkspaceCursor, error) {
	c := s.cursors[scope]
	c.ServerID = scope.ServerID
	c.AccountID = scope.AccountID
	c.WorkspaceID = scope.WorkspaceID
	return c, nil
}

func (s *modelState) SaveCursor(c syncengine.WorkspaceCursor) error {
	s.cursors[c.Scope()] = c
	return nil
}

func (s *modelState) LoadOutbox() ([]syncengine.OutboxEntry, error) { return slices.Clone(s.outbox), nil }
func (s *modelState) SaveOutbox(entries []syncengine.OutboxEntry) error {
	s.outbox = slices.Clone(entries)
	return nil
}
func (s *modelState) LoadConflict(scope conflictcheckpoint.Scope) (*syncengine.StoredConflict, error) {
	c, ok := s.conflicts[scope]
	if !ok {
		return nil, nil
	}
	return &c, nil
}
func (s *modelState) SaveConflict(c syncengine.StoredConflict) error {
	s.conflicts[c.Checkpoint.Scope] = c
	return nil
}
func (s *modelState) ClearConflict(scope conflictcheckpoint.Scope) error {
	delete(s.conflicts, scope)
	return nil
}
