// SPDX-License-Identifier: MIT

package appstate

import (
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/workflow"
)

func openTasksWithTitle(a *App, title string) int {
	n := 0
	for _, tk := range a.Tasks() {
		if tk.Status == domain.StatusOpen && tk.Title == title {
			n++
		}
	}
	return n
}

// M1: the txn-added trigger fires from PutTransaction on a NEW transaction, and
// NOT on an edit of an existing one.
func TestTriggerFiresOnNewNotEdit(t *testing.T) {
	a := newApp(t, false)
	seedAccount(t, a, 0)
	_ = a.store.PutWorkflow(workflow.Workflow{
		ID: "wf", Name: "Tag", Enabled: true,
		Trigger: workflow.Trigger{Kind: workflow.TriggerTxnAdded}, // no condition → always
		Actions: []workflow.Action{{Kind: workflow.ActionCreateTask, Title: "New txn"}},
	})

	tx := domain.Transaction{ID: "t1", AccountID: "acc1", Date: thisMonth(), Desc: "Buy", Amount: money.New(-100, "USD")}
	if err := a.PutTransaction(tx); err != nil {
		t.Fatalf("add: %v", err)
	}
	if got := len(a.WorkflowRuns()); got != 1 {
		t.Fatalf("new add should fire once: runs=%d", got)
	}

	// Edit the same transaction (same ID) — must NOT fire again.
	tx.Desc = "Buy (edited)"
	if err := a.PutTransaction(tx); err != nil {
		t.Fatalf("edit: %v", err)
	}
	if got := len(a.WorkflowRuns()); got != 1 {
		t.Errorf("edit should not fire the trigger: runs=%d, want 1", got)
	}
}

// M2 + bulk (C92): importing rows fires the txn-added trigger PER imported row so
// txn_*-conditioned workflows (routing by payee, flagging by amount) see each
// transaction's context — but a createTask action stays idempotent, so an
// unconditioned createTask still yields a single open task, not one per row.
func TestBulkImportFiresPerRowTaskIdempotent(t *testing.T) {
	a := newApp(t, false)
	seedAccount(t, a, 0)
	_ = a.store.PutWorkflow(workflow.Workflow{
		ID: "wf", Name: "Note", Enabled: true,
		Trigger: workflow.Trigger{Kind: workflow.TriggerTxnAdded},
		Actions: []workflow.Action{{Kind: workflow.ActionCreateTask, Title: "Imported batch"}},
	})
	csv := "date,account_id,desc,amount\n2026-06-10,Checking,Row one,-10\n2026-06-11,Checking,Row two,-20\n2026-06-12,Checking,Row three,-30\n"
	res, err := a.ImportTransactionsCSV([]byte(csv), "", "")
	n := res.Imported
	if err != nil {
		t.Fatalf("import: %v", err)
	}
	if n != 3 {
		t.Fatalf("imported %d rows, want 3", n)
	}
	if runs := len(a.WorkflowRuns()); runs != 3 {
		t.Errorf("bulk import should fire per imported row, got %d runs, want 3", runs)
	}
	if got := openTasksWithTitle(a, "Imported batch"); got != 1 {
		t.Errorf("createTask should be idempotent, got %d tasks", got)
	}
}

// C86: re-importing the same CSV must NOT double the transactions — rows already
// present (same account + date + amount + description) are skipped.
func TestReimportCSVDeduplicates(t *testing.T) {
	a := newApp(t, false)
	seedAccount(t, a, 0)
	csv := "date,account_id,desc,amount\n2026-06-10,Checking,Coffee,-10\n2026-06-11,Checking,Lunch,-20\n"
	if res, err := a.ImportTransactionsCSV([]byte(csv), "", ""); err != nil || res.Imported != 2 {
		t.Fatalf("first import: imported=%d err=%v, want 2", res.Imported, err)
	}
	// Same file again: every row is a duplicate, so nothing new is written.
	res, err := a.ImportTransactionsCSV([]byte(csv), "", "")
	n := res.Imported
	if err != nil {
		t.Fatalf("second import: %v", err)
	}
	if n != 0 {
		t.Errorf("re-import added %d rows, want 0 (all duplicates)", n)
	}
	if total := len(a.Transactions()); total != 2 {
		t.Errorf("after re-import have %d transactions, want 2 (no doubling)", total)
	}
}

// A disabled workflow does not fire on its trigger.
func TestDisabledWorkflowNotTriggered(t *testing.T) {
	a := newApp(t, false)
	seedAccount(t, a, 0)
	_ = a.store.PutWorkflow(workflow.Workflow{
		ID: "wf", Name: "Off", Enabled: false,
		Trigger: workflow.Trigger{Kind: workflow.TriggerTxnAdded},
		Actions: []workflow.Action{{Kind: workflow.ActionCreateTask, Title: "Should not appear"}},
	})
	_ = a.PutTransaction(domain.Transaction{ID: "t1", AccountID: "acc1", Date: thisMonth(), Desc: "Buy", Amount: money.New(-100, "USD")})
	if openTasksWithTitle(a, "Should not appear") != 0 {
		t.Error("disabled workflow created a task")
	}
	if len(a.WorkflowRuns()) != 0 {
		t.Error("disabled workflow recorded a run")
	}
}

// The keystone value: a txn-added workflow can see the triggering transaction and
// act on it — categorize by payee, flag by amount.
func TestTransactionRouting(t *testing.T) {
	a := newApp(t, false)
	seedAccount(t, a, 0)
	_ = a.PutCategory(domain.Category{ID: "dining", Name: "Dining", Kind: domain.KindExpense})
	// Route: anything from a bistro → Dining category.
	_ = a.store.PutWorkflow(workflow.Workflow{
		ID: "route", Name: "Dining router", Enabled: true,
		Trigger: workflow.Trigger{Kind: workflow.TriggerTxnAdded}, Condition: `contains(txn_payee, "bistro")`,
		Actions: []workflow.Action{{Kind: workflow.ActionSetCategory, CategoryID: "dining"}},
	})
	// Flag big spends for review.
	_ = a.store.PutWorkflow(workflow.Workflow{
		ID: "flag", Name: "Big spend flag", Enabled: true,
		Trigger: workflow.Trigger{Kind: workflow.TriggerTxnAdded}, Condition: "txn_abs > 200",
		Actions: []workflow.Action{{Kind: workflow.ActionFlagReview}},
	})

	// A small bistro charge: categorized, not flagged.
	_ = a.PutTransaction(domain.Transaction{ID: "t1", AccountID: "acc1", Date: thisMonth(), Payee: "Bistro Roma", Desc: "dinner", Amount: money.New(-3000, "USD")})
	t1, _, _ := a.store.GetTransaction("t1")
	if t1.CategoryID != "dining" {
		t.Errorf("bistro txn not routed to Dining: %q", t1.CategoryID)
	}
	if hasTag(t1.Tags, workflow.ReviewTag) {
		t.Error("small txn should not be flagged for review")
	}

	// A large non-bistro charge: flagged, not categorized by the router.
	_ = a.PutTransaction(domain.Transaction{ID: "t2", AccountID: "acc1", Date: thisMonth(), Payee: "Electronics Store", Desc: "laptop", Amount: money.New(-150000, "USD")})
	t2, _, _ := a.store.GetTransaction("t2")
	if !hasTag(t2.Tags, workflow.ReviewTag) {
		t.Errorf("big txn not flagged: tags=%v", t2.Tags)
	}
	if t2.CategoryID == "dining" {
		t.Error("non-bistro txn wrongly routed to Dining")
	}
}

func hasTag(tags []string, tag string) bool {
	for _, x := range tags {
		if x == tag {
			return true
		}
	}
	return false
}

// m1: the clock seam makes month-scoped figures deterministic.
func TestClockSeamDrivesMonthScope(t *testing.T) {
	a := newApp(t, false)
	seedAccount(t, a, 0)
	// Pin "now" to January 2020.
	a.now = func() time.Time { return time.Date(2020, 1, 15, 0, 0, 0, 0, time.UTC) }
	// Income inside the pinned month counts; income outside it does not.
	_ = a.PutTransaction(domain.Transaction{ID: "in", AccountID: "acc1", Date: time.Date(2020, 1, 10, 0, 0, 0, 0, time.UTC), Desc: "Jan pay", Amount: money.New(300000, "USD")})
	_ = a.PutTransaction(domain.Transaction{ID: "out", AccountID: "acc1", Date: time.Date(2026, 6, 10, 0, 0, 0, 0, time.UTC), Desc: "Other", Amount: money.New(999999, "USD")})
	vars := a.engineVars()
	if vars["income"] != 3000 {
		t.Errorf("income = %v, want 3000 (only the pinned-month txn)", vars["income"])
	}
}
