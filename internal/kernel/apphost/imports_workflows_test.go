// SPDX-License-Identifier: MIT

package apphost

import (
	"context"
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/documents"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/rules"
	"github.com/monstercameron/CashFlux/internal/store"
	"github.com/monstercameron/CashFlux/internal/syncengine"
	"github.com/monstercameron/CashFlux/internal/workflow"
)

// importsWithWorkflows is a household with a workflow that files every purchase under Fun and asks
// for a look at it.
func importsWithWorkflows(t *testing.T) imports {
	t.Helper()
	f, _ := withCopies(t, domain.Account{OpeningBalance: money.New(100_00, "USD")})
	kerneltest.Seed(t, f, kernel.Categories, domain.Category{ID: "fun", Name: "Fun", Kind: domain.KindExpense})
	kerneltest.Seed(t, f, kernel.Workflows, workflow.Workflow{ID: "sort", Name: "Sort", Enabled: true,
		Trigger: workflow.Trigger{Kind: workflow.TriggerTxnAdded},
		Actions: []workflow.Action{
			{Kind: workflow.ActionSetCategory, CategoryID: "fun"},
			{Kind: workflow.ActionCreateTask, Title: "Look at {{txn_payee}}"},
		}})
	return imports{t, f, documents.New(f.Kernel)}
}

func TestAnImportThatIsTakenBackTakesBackWhatItStarted(t *testing.T) {
	i := importsWithWorkflows(t)
	i.add("first", shopInMarch)
	// The text of a line stands for the payee it does not have, or both to-dos would have one title.
	if runs, todos := kerneltest.All(t, i.Fixture, kernel.WorkflowRuns), kerneltest.All(t, i.Fixture, kernel.Tasks); len(runs) != 2 || len(todos) != 2 {
		t.Fatalf("the import started %+v and left %+v", runs, todos)
	}
	if _, err := i.api.TakeBack(t.Context(), "first", documents.ChangedRemove); err != nil {
		t.Fatal(err)
	}
	if runs, todos := kerneltest.All(t, i.Fixture, kernel.WorkflowRuns), kerneltest.All(t, i.Fixture, kernel.Tasks); len(runs) != 0 || len(todos) != 0 {
		t.Errorf("left are %+v and %+v", runs, todos)
	}
}

func TestAnImportThatIsAddedAgainStartsItsWorkflowsAgain(t *testing.T) {
	i := importsWithWorkflows(t)
	i.add("first", shopInMarch)
	if _, err := i.api.TakeBack(t.Context(), "first", documents.ChangedRemove); err != nil {
		t.Fatal(err)
	}
	i.add("second", shopInMarch)
	rows := kerneltest.All(t, i.Fixture, kernel.Transactions)
	if len(rows) != 2 || slices.ContainsFunc(rows, func(row domain.Transaction) bool { return row.CategoryID != "fun" }) {
		t.Errorf("the entries are %+v", rows)
	}
}

// In the sample household, wf-flag-big tags an imported purchase over 200.00 with needs-review, and
// leaves a deposit alone. Neither counts as a change, so taking the import back asks nothing (#866).
func TestSampleHouseholdPurchaseFlaggedByWorkflowIsNoChange(t *testing.T) {
	_, host := emptyHost(t)
	if _, err := host.Setup.LoadSample(t.Context()); err != nil {
		t.Fatal(err)
	}
	accounts, err := kernel.Query(t.Context(), host.Kernel, func(r kernel.Reader) ([]domain.Account, error) {
		return kernel.List(r, kernel.Accounts)
	})
	if err != nil {
		t.Fatal(err)
	}
	at := slices.IndexFunc(accounts, func(a domain.Account) bool { return a.Name == "Joint Checking" })
	if at < 0 {
		t.Fatal("sample household has no Joint Checking account")
	}
	checkingID := accounts[at].ID
	day := host.Kernel.Now().UTC().Format("01/02/2006")
	csv := fmt.Sprintf("Date,Description,Amount\n%s,CLIENT DEPOSIT,1250.00\n%s,CORNER MARKET,-318.00\n%s,BAKERY,-6.50\n%s,BUS FARE,-2.75\n", day, day, day, day)
	before, err := kernel.Query(t.Context(), host.Kernel, func(r kernel.Reader) (int, error) {
		rows, err := kernel.List(r, kernel.Transactions)
		return len(rows), err
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := host.Documents.Read(t.Context(), "deposit-import", documents.File{Name: "deposit.csv", AccountID: checkingID, Data: []byte(csv)}); err != nil {
		t.Fatal(err)
	}
	review, err := host.Documents.Review(t.Context(), "deposit-import")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := host.Documents.Add(t.Context(), "deposit-import", review.Stamp); err != nil {
		t.Fatal(err)
	}
	rows, err := kernel.Query(t.Context(), host.Kernel, func(r kernel.Reader) ([]domain.Transaction, error) {
		return kernel.List(r, kernel.Transactions)
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != before+4 {
		t.Fatalf("got %d transactions, want %d", len(rows), before+4)
	}
	for _, row := range rows {
		if row.SourceDocID != "deposit-import" {
			continue
		}
		if flagged, want := slices.Contains(row.Tags, workflow.ReviewTag), row.Amount.Amount == -318_00; flagged != want {
			t.Errorf("wf-flag-big flagged the entry of %d: %t, want %t", row.Amount.Amount, flagged, want)
		}
	}
	details, err := host.Documents.Details(t.Context(), "deposit-import")
	if err != nil {
		t.Fatal(err)
	}
	if details.Changed != 0 || details.Ticked != 0 {
		t.Fatalf("details = (changed %d, ticked %d), want (0, 0)", details.Changed, details.Ticked)
	}
	back, err := host.Documents.TakeBack(t.Context(), "deposit-import", documents.ChangedAsk)
	if err != nil {
		t.Fatalf("TakeBack refused: %v", err)
	}
	after, err := kernel.Query(t.Context(), host.Kernel, func(r kernel.Reader) (int, error) {
		rows, err := kernel.List(r, kernel.Transactions)
		return len(rows), err
	})
	if err != nil {
		t.Fatal(err)
	}
	if after != before {
		t.Fatalf("left %d transactions, want %d", after, before)
	}
	if _, err := host.Kernel.Undo(t.Context(), back); err != nil {
		t.Fatal(err)
	}
	details, err = host.Documents.Details(t.Context(), "deposit-import")
	if err != nil {
		t.Fatal(err)
	}
	if details.Changed != 0 {
		t.Errorf("after Undo, details.Changed = %d, want 0", details.Changed)
	}
}

// Rules run before booking and workflows run after it in the same command. Neither counts as a
// change by a person (#866).
func TestWhatRulesAndWorkflowsDidToAnImportIsNoChange(t *testing.T) {
	f, _ := withCopies(t, domain.Account{OpeningBalance: money.New(100_00, "USD")})
	kerneltest.Seed(t, f, kernel.Members, domain.Member{ID: "m1", Name: "Pat"})
	kerneltest.Seed(t, f, kernel.Categories, domain.Category{ID: "food", Name: "Food", Kind: domain.KindExpense})
	kerneltest.Seed(t, f, kernel.Rules,
		rules.Rule{
			ID: "r-big", Match: "ACME DEPOSIT", SetTags: []string{"income"}, RenameDesc: "Acme Payroll",
			SetBillAccountID: "sav", SetMemberID: "m1", SetExcludeFromReports: true, Order: 1,
		},
		rules.Rule{
			ID: "r-coffee", Match: "CAFE", SetCategoryID: "food", SetTags: []string{"coffee"}, SetReviewed: true, Order: 2,
		},
	)
	kerneltest.Seed(t, f, kernel.Workflows,
		workflow.Workflow{
			ID: "wf-big", Name: "Flag big", Enabled: true,
			Trigger: workflow.Trigger{Kind: workflow.TriggerTxnAdded}, Condition: "txn_abs > 200",
			Actions: []workflow.Action{{Kind: workflow.ActionFlagReview}, {Kind: workflow.ActionAddTag, Tag: "large"}},
		},
	)
	i := imports{t, f, documents.New(f.Kernel)}
	i.add("rules-and-wf", "03/14/2026,ACME DEPOSIT,1250.00\n03/15/2026,CAFE,-3.00\n")
	rows := kerneltest.All(t, f, kernel.Transactions)
	if len(rows) != 2 {
		t.Fatalf("got %d transactions, want 2", len(rows))
	}
	depositAt := slices.IndexFunc(rows, func(r domain.Transaction) bool { return r.Amount.Amount == 1250_00 })
	if depositAt < 0 {
		t.Fatalf("deposit missing: %+v", rows)
	}
	deposit := rows[depositAt]
	if deposit.Desc != "Acme Payroll" || !deposit.ExcludeFromReports || deposit.BillAccountID != "sav" || deposit.PrimaryOwner() != "m1" {
		t.Errorf("rule fields missing on deposit: %+v", deposit)
	}
	for _, tag := range []string{"income", workflow.ReviewTag, "large"} {
		if !slices.Contains(deposit.Tags, tag) {
			t.Errorf("deposit tags %v missing %q", deposit.Tags, tag)
		}
	}
	coffeeAt := slices.IndexFunc(rows, func(r domain.Transaction) bool { return r.Amount.Amount == -3_00 })
	if coffeeAt < 0 || rows[coffeeAt].CategoryID != "food" || !rows[coffeeAt].Reviewed || !slices.Contains(rows[coffeeAt].Tags, "coffee") {
		t.Errorf("rule did not apply to cafe: %+v", rows)
	}
	details, err := i.api.Details(t.Context(), "rules-and-wf")
	if err != nil {
		t.Fatal(err)
	}
	if details.Changed != 0 {
		t.Fatalf("details.Changed = %d, want 0", details.Changed)
	}
	back, err := i.api.TakeBack(t.Context(), "rules-and-wf", documents.ChangedAsk)
	if err != nil {
		t.Fatalf("TakeBack refused: %v", err)
	}
	if left := kerneltest.All(t, f, kernel.Transactions); len(left) != 0 {
		t.Errorf("left %+v", left)
	}
	if _, err := f.Kernel.Undo(t.Context(), back); err != nil {
		t.Fatal(err)
	}
	if details, err = i.api.Details(t.Context(), "rules-and-wf"); err != nil || details.Changed != 0 {
		t.Errorf("after Undo: changed=%d, err=%v", details.Changed, err)
	}
}

// A repeating bill covering an imported payment (along with a workflow flagging it) is no change
// by a person, and taking the import back removes both the payment and its match (#866).
func TestRepeatingCoverOnAnImportIsNoChange(t *testing.T) {
	f, _ := withCopies(t, domain.Account{OpeningBalance: money.New(2000_00, "USD")})
	now := f.Clock.Now().UTC()
	due := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC)
	kerneltest.Seed(t, f, kernel.Categories, domain.Category{ID: "home", Name: "Home", Kind: domain.KindExpense})
	kerneltest.Seed(t, f, kernel.Recurring, domain.Recurring{
		ID: "bill-rent", Label: "Rent", Amount: money.New(-900_00, "USD"),
		Cadence: domain.CadenceMonthly, NextDue: due, AccountID: "chk", CategoryID: "home",
	})
	kerneltest.Seed(t, f, kernel.Workflows, workflow.Workflow{
		ID: "wf-flag-big", Name: "Flag large purchases", Enabled: true,
		Trigger: workflow.Trigger{Kind: workflow.TriggerTxnAdded}, Condition: "txn_abs > 200",
		Actions: []workflow.Action{{Kind: workflow.ActionFlagReview}},
	})
	i := imports{t, f, documents.New(f.Kernel)}
	i.add("bill-import", fmt.Sprintf("%s,Rent,-900.00\n", due.Format("01/02/2006")))
	rows := kerneltest.All(t, f, kernel.Transactions)
	if len(rows) != 1 || !slices.Contains(rows[0].Tags, workflow.ReviewTag) {
		t.Fatalf("expected 1 tagged rent transaction, got %+v", rows)
	}
	links := kerneltest.All(t, f, kernel.TxnLinks)
	if len(links) != 1 || links[0].Kind != domain.TxnLinkBillMatch || links[0].RecurringID != "bill-rent" {
		t.Fatalf("expected recurring cover link, got %+v", links)
	}
	details, err := i.api.Details(t.Context(), "bill-import")
	if err != nil {
		t.Fatal(err)
	}
	if details.Changed != 0 || details.Ticked != 0 {
		t.Fatalf("details = (changed %d, ticked %d), want (0, 0)", details.Changed, details.Ticked)
	}
	back, err := i.api.TakeBack(t.Context(), "bill-import", documents.ChangedAsk)
	if err != nil {
		t.Fatalf("TakeBack refused: %v", err)
	}
	if len(kerneltest.All(t, f, kernel.Transactions)) != 0 || len(kerneltest.All(t, f, kernel.TxnLinks)) != 0 {
		t.Errorf("left transactions or links after TakeBack")
	}
	if _, err := f.Kernel.Undo(t.Context(), back); err != nil {
		t.Fatal(err)
	}
	if details, err = i.api.Details(t.Context(), "bill-import"); err != nil || details.Changed != 0 {
		t.Errorf("after Undo: changed=%d, err=%v", details.Changed, err)
	}
	if len(kerneltest.All(t, f, kernel.TxnLinks)) != 1 {
		t.Errorf("Undo did not restore the recurring cover link")
	}
}

func recordChangesOf(d *syncedDevice, receipts ...kernel.Receipt) []store.RecordChange {
	var out []store.RecordChange
	for _, r := range receipts {
		for _, c := range r.Changes {
			out = append(out, store.RecordChange{Table: c.Table, ID: c.ID, Before: c.Before, After: c.After})
		}
		if r.EntryID != "" && d != nil {
			if row, _, err := d.app.Store().GetRecord(context.Background(), kernel.History.Table(), r.EntryID); err == nil && row.Data != nil {
				out = append(out, store.RecordChange{Table: kernel.History.Table(), ID: r.EntryID, After: row.Data})
			}
		}
	}
	return out
}

func addDepositImport(t *testing.T, d *syncedDevice, id string) []store.RecordChange {
	t.Helper()
	day := d.host.Kernel.Now().UTC().Format("01/02/2006")
	csv := fmt.Sprintf("Date,Description,Amount\n%s,CLIENT DEPOSIT,1250.00\n%s,CORNER MARKET,-18.00\n", day, day)
	readRec, err := d.host.Documents.Read(t.Context(), id, documents.File{Name: id + ".csv", AccountID: "chk", Data: []byte(csv)})
	if err != nil {
		t.Fatal(err)
	}
	review, err := d.host.Documents.Review(t.Context(), id)
	if err != nil {
		t.Fatal(err)
	}
	if slices.ContainsFunc(review.Questions, func(q documents.Question) bool { return q.Open }) || review.Counts.Need > 0 {
		t.Fatalf("review has open questions %+v or doubts %+v", review.Questions, review.Lines.Need)
	}
	addRec, err := d.host.Documents.Add(t.Context(), id, review.Stamp)
	if err != nil {
		t.Fatal(err)
	}
	return recordChangesOf(d, readRec.Receipt, addRec)
}

// Combining datasets on sync keeps the post-automation print next to its transaction, so an
// import touched only by a workflow still reports Changed 0 and takes back without asking (#866).
func TestCombiningAnAutomationTouchedImportOnSyncIsNoChange(t *testing.T) {
	base := func(t *testing.T) []byte {
		t.Helper()
		ds := store.EmptyDataset()
		ds.Settings.BaseCurrency = "USD"
		ds.Accounts = []domain.Account{{
			ID: "chk", Name: "Checking", Type: domain.TypeChecking, Class: domain.ClassAsset,
			Currency: "USD", OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared, OpeningBalance: money.New(100_00, "USD"),
		}}
		ds.Workflows = []workflow.Workflow{{
			ID: "wf-flag-big", Name: "Flag large purchases", Enabled: true,
			Trigger: workflow.Trigger{Kind: workflow.TriggerTxnAdded}, Condition: "txn_abs > 200",
			Actions: []workflow.Action{{Kind: workflow.ActionFlagReview}},
		}}
		raw, err := store.Export(ds)
		if err != nil {
			t.Fatal(err)
		}
		return raw
	}

	t.Run("non-overlapping merge", func(t *testing.T) {
		raw := base(t)
		here, there := newDevice(t, raw), newDevice(t, raw)
		localPending := addDepositImport(t, here, "first")
		otherRec, err := there.host.Kernel.Do(t.Context(), kernel.Command{Name: "test.manual", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
			return kernel.Create(tx, kernel.Transactions, domain.Transaction{
				ID: "manual", AccountID: "chk", Date: tx.Today(), Desc: "Coffee", Amount: money.New(-4_00, "USD"), Source: domain.TxnSourceManual,
			})
		}})
		if err != nil {
			t.Fatal(err)
		}
		reconciled := syncengine.ReconcileBatches(localPending, false, []syncengine.ChangeBatch{{
			Kind: syncengine.BatchKindRecords, Changes: recordChangesOf(there, otherRec),
		}})
		for name, pending := range map[string][]store.RecordChange{"change by change": localPending, "as wholes": nil} {
			merged, _, err := syncengine.MergeDatasets(deviceFile(t, here), deviceFile(t, there), pending, reconciled.CollidingKeys, syncengine.PreferLocal)
			if err != nil {
				t.Fatalf("%s: %v", name, err)
			}
			both := newDevice(t, merged)
			rows := both.app.Transactions()
			if len(rows) != 3 {
				t.Fatalf("%s: got %d transactions, want 3", name, len(rows))
			}
			if !slices.ContainsFunc(rows, func(r domain.Transaction) bool {
				return r.Amount.Amount == 1250_00 && slices.Contains(r.Tags, workflow.ReviewTag)
			}) {
				t.Fatalf("%s: deposit lost needs-review tag: %+v", name, rows)
			}
			details, err := both.host.Documents.Details(t.Context(), "first")
			if err != nil {
				t.Fatalf("%s: %v", name, err)
			}
			if details.Changed != 0 {
				t.Fatalf("%s: details.Changed = %d, want 0", name, details.Changed)
			}
			if _, err := both.host.Documents.TakeBack(t.Context(), "first", documents.ChangedAsk); err != nil {
				t.Fatalf("%s: TakeBack refused: %v", name, err)
			}
			if left := both.app.Transactions(); len(left) != 1 || left[0].ID != "manual" {
				t.Errorf("%s: left %+v, want only manual", name, left)
			}
		}
	})

	t.Run("same import with different workflow state", func(t *testing.T) {
		raw := base(t)
		here, there := newDevice(t, raw), newDevice(t, raw)
		localPending := addDepositImport(t, here, "first")
		disableRec, err := there.host.Kernel.Do(t.Context(), kernel.Command{Name: "test.disable", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
			wf, err := kernel.Require(tx, kernel.Workflows, "wf-flag-big")
			if err != nil {
				return err
			}
			wf.Enabled = false
			return kernel.Put(tx, kernel.Workflows, wf)
		}})
		if err != nil {
			t.Fatal(err)
		}
		remotePending := append(recordChangesOf(there, disableRec), addDepositImport(t, there, "first")...)
		reconciled := syncengine.ReconcileBatches(localPending, false, []syncengine.ChangeBatch{{
			Kind: syncengine.BatchKindRecords, Changes: remotePending,
		}})
		if !reconciled.HasConflict {
			t.Fatal("expected colliding keys when both devices added the same import")
		}
		for _, prefer := range []syncengine.MergePreference{syncengine.PreferLocal, syncengine.PreferServer} {
			for name, pending := range map[string][]store.RecordChange{"change by change": localPending, "as wholes": nil} {
				merged, _, err := syncengine.MergeDatasets(deviceFile(t, here), deviceFile(t, there), pending, reconciled.CollidingKeys, prefer)
				if err != nil {
					t.Fatalf("%s/%s: %v", prefer, name, err)
				}
				both := newDevice(t, merged)
				rows := both.app.Transactions()
				if len(rows) != 2 {
					t.Fatalf("%s/%s: got %d transactions, want 2", prefer, name, len(rows))
				}
				at := slices.IndexFunc(rows, func(r domain.Transaction) bool { return r.Amount.Amount == 1250_00 })
				if at < 0 {
					t.Fatalf("%s/%s: deposit missing: %+v", prefer, name, rows)
				}
				wantFlagged := prefer == syncengine.PreferLocal
				if gotFlagged := slices.Contains(rows[at].Tags, workflow.ReviewTag); gotFlagged != wantFlagged {
					t.Errorf("%s/%s: needs-review=%v, want %v (tags=%v)", prefer, name, gotFlagged, wantFlagged, rows[at].Tags)
				}
				details, err := both.host.Documents.Details(t.Context(), "first")
				if err != nil {
					t.Fatalf("%s/%s: %v", prefer, name, err)
				}
				if details.Changed != 0 {
					t.Fatalf("%s/%s: details.Changed = %d, want 0", prefer, name, details.Changed)
				}
				if _, err := both.host.Documents.TakeBack(t.Context(), "first", documents.ChangedAsk); err != nil {
					t.Fatalf("%s/%s: TakeBack refused: %v", prefer, name, err)
				}
			}
		}
	})
}
