// SPDX-License-Identifier: MIT

package apphost_test

import (
	"io"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/appstate"
	"github.com/monstercameron/CashFlux/internal/artifactstore"
	"github.com/monstercameron/CashFlux/internal/device"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/integrity"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/accounts"
	"github.com/monstercameron/CashFlux/internal/kernel/activity"
	"github.com/monstercameron/CashFlux/internal/kernel/apphost"
	"github.com/monstercameron/CashFlux/internal/kernel/documents"
	"github.com/monstercameron/CashFlux/internal/kernelread"
	"github.com/monstercameron/CashFlux/internal/money"
)

// Restore a backup over a used household, then inspect and undo in Activity as well as
// going back to the kept safety copy.
func TestBackupRestoredOverUsedHouseholdAndActivityUndo(t *testing.T) {
	ctx := t.Context()
	now := time.Date(2026, 7, 15, 12, 0, 0, 0, time.UTC)

	// 1. Build household A (the backup source) with an account added via kernel so it has Activity history.
	appA, err := appstate.New(io.Discard, false)
	if err != nil {
		t.Fatal(err)
	}
	appA.SetClock(func() time.Time { return now })
	hostA, err := apphost.New(appA, apphost.Options{Files: artifactstore.NewMemoryFiles(func() time.Time { return now })})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := hostA.Accounts.Add(ctx, accounts.Draft{
		ID:      "backup-checking",
		Details: accounts.Draft{}.Details,
	}); err == nil {
		t.Fatal("empty draft unexpectedly succeeded")
	}
	start := accounts.Start{Amount: money.New(500_00, "USD"), Now: true}
	var draftA accounts.Draft
	draftA.ID = "backup-checking"
	draftA.Name = "Backup Checking"
	draftA.Type = domain.TypeChecking
	draftA.Currency = "USD"
	draftA.OwnerID = domain.GroupOwnerID
	draftA.Start = &start
	if _, err := hostA.Accounts.Add(ctx, draftA); err != nil {
		t.Fatalf("add Backup Checking: %v", err)
	}
	devA := device.New(appA, device.Options{Files: artifactstore.NewMemoryFiles(func() time.Time { return now })})
	backupFile, err := devA.Backup(ctx, "")
	if err != nil {
		t.Fatalf("Backup: %v", err)
	}

	// 2. Build household B (the used household) with its own accounts & edits.
	appB, err := appstate.New(io.Discard, false)
	if err != nil {
		t.Fatal(err)
	}
	appB.SetClock(func() time.Time { return now.Add(time.Hour) })
	filesB := artifactstore.NewMemoryFiles(func() time.Time { return now.Add(time.Hour) })
	devB := device.New(appB, device.Options{Files: filesB})
	hostB, err := apphost.New(appB, apphost.Options{Files: filesB, Settings: devB})
	if err != nil {
		t.Fatal(err)
	}

	var draftB accounts.Draft
	draftB.ID = "live-checking"
	draftB.Name = "Live Checking"
	draftB.Type = domain.TypeChecking
	draftB.Currency = "USD"
	draftB.OwnerID = domain.GroupOwnerID
	startB := accounts.Start{Amount: money.New(900_00, "USD"), Now: true}
	draftB.Start = &startB
	if _, err := hostB.Accounts.Add(ctx, draftB); err != nil {
		t.Fatalf("add Live Checking: %v", err)
	}

	// 3. Restore backup A over used household B.
	in, err := devB.Read(ctx, backupFile.Name, backupFile.Data, "")
	if err != nil {
		t.Fatalf("devB.Read: %v", err)
	}
	keptCopy, err := devB.Accept(ctx, in.ID)
	if err != nil {
		t.Fatalf("devB.Accept: %v", err)
	}
	if keptCopy == nil || keptCopy.ID == "" {
		t.Fatal("Accept over used household did not keep a safety copy")
	}

	// Verify restored state shows Backup Checking (not Live Checking).
	pageAfterRestore, err := hostB.Accounts.Page(ctx, accounts.View{})
	if err != nil {
		t.Fatalf("Accounts.Page after restore: %v", err)
	}
	if pageAfterRestore.Accounts != 1 || pageAfterRestore.Opening.Cash.Amount.Amount != 500_00 {
		t.Fatalf("after restore: accounts=%d cash=%v", pageAfterRestore.Accounts, pageAfterRestore.Opening.Cash.Amount)
	}

	// 4. Inspect Activity after restore: undo the restored entry ("Backup Checking" add) in Activity!
	actPage, err := hostB.Activity.Page(ctx, activity.View{})
	if err != nil {
		t.Fatalf("Activity.Page after restore: %v", err)
	}
	if len(actPage.Days) == 0 || len(actPage.Days[0].Changes) == 0 {
		t.Fatalf("expected Activity entries from restored backup, got %+v", actPage)
	}
	firstChange := actPage.Days[0].Changes[0]
	plan, err := hostB.Activity.Plan(ctx, firstChange.ID)
	if err != nil {
		t.Fatalf("Activity.Plan(%s): %v", firstChange.ID, err)
	}
	if plan.Blocked != activity.NotBlocked {
		t.Fatalf("Activity.Plan blocked: %+v", plan)
	}
	if _, err := hostB.Activity.Undo(ctx, firstChange.ID, plan.Stamp); err != nil {
		t.Fatalf("Activity.Undo(%s): %v", firstChange.ID, err)
	}
	pageAfterUndo, err := hostB.Accounts.Page(ctx, accounts.View{})
	if err != nil {
		t.Fatalf("Accounts.Page after Activity.Undo: %v", err)
	}
	if pageAfterUndo.Accounts != 0 {
		t.Fatalf("after Activity.Undo of restored account: accounts=%d, want 0", pageAfterUndo.Accounts)
	}

	// 5. Go back to the safety copy kept before restore -> Live Checking ($900) is back!
	if _, err := devB.GoBack(ctx, keptCopy.ID); err != nil {
		t.Fatalf("devB.GoBack: %v", err)
	}
	pageBack, err := hostB.Accounts.Page(ctx, accounts.View{})
	if err != nil {
		t.Fatalf("Accounts.Page after GoBack: %v", err)
	}
	if pageBack.Accounts != 1 || pageBack.Opening.Cash.Amount.Amount != 900_00 {
		t.Fatalf("after GoBack: accounts=%d cash=%v, want 1 and 90000", pageBack.Accounts, pageBack.Opening.Cash.Amount)
	}

	// Verify full books integrity after restore -> Activity undo -> GoBack.
	findings, err := kernel.Query(ctx, hostB.Kernel, func(r kernel.Reader) ([]integrity.Finding, error) {
		in, err := kernelread.Books(r, hostB.Kernel.Today())
		if err != nil {
			return nil, err
		}
		return integrity.Run(in), nil
	})
	if err != nil {
		t.Fatalf("integrity query: %v", err)
	}
	for _, f := range findings {
		if f.Severity == integrity.SevWarning {
			t.Fatalf("integrity warning after restore/undo/goback: %+v", f)
		}
	}
}

// File imported into an account that is then deleted (and undone): store stays consistent and
// removing the account or taking back the import never crashes or leaves dangling references.
func TestFileForAnAccountThatIsThenDeleted(t *testing.T) {
	ctx := t.Context()
	now := time.Date(2026, 7, 15, 12, 0, 0, 0, time.UTC)
	app, err := appstate.New(io.Discard, false)
	if err != nil {
		t.Fatal(err)
	}
	app.SetClock(func() time.Time { return now })
	host, err := apphost.New(app, apphost.Options{Files: artifactstore.NewMemoryFiles(func() time.Time { return now })})
	if err != nil {
		t.Fatal(err)
	}
	var draft accounts.Draft
	draft.ID = "savings"
	draft.Name = "Savings"
	draft.Type = domain.TypeSavings
	draft.Currency = "USD"
	draft.OwnerID = domain.GroupOwnerID
	if _, err := host.Accounts.Add(ctx, draft); err != nil {
		t.Fatalf("Add savings: %v", err)
	}

	out, err := host.Documents.Read(ctx, "to-del", documents.File{
		Name: "savings.csv", Data: []byte("Date,Description,Amount\n2026-07-01,Interest,15.00\n2026-07-02,Fee,-5.00\n"), AccountID: "savings",
	})
	if err != nil {
		t.Fatalf("Documents.Read: %v", err)
	}
	rev, err := host.Documents.Review(ctx, out.ImportID)
	if err != nil {
		t.Fatalf("Documents.Review: %v", err)
	}
	if _, err := host.Documents.Add(ctx, out.ImportID, rev.Stamp); err != nil {
		t.Fatalf("Documents.Add: %v", err)
	}

	// An account with imported transactions cannot be deleted while transactions exist.
	if _, err := host.Accounts.Remove(ctx, "savings"); err == nil {
		t.Fatal("Remove succeeded on an account that has imported transactions")
	}

	// Take back the import, then delete the account, then verify second TakeBack and Undo.
	if _, err := host.Documents.TakeBack(ctx, out.ImportID, documents.ChangedRemove); err != nil {
		t.Fatalf("Documents.TakeBack: %v", err)
	}
	rmReceipt, err := host.Accounts.Remove(ctx, "savings")
	if err != nil {
		t.Fatalf("Accounts.Remove savings after TakeBack: %v", err)
	}
	if r, err := host.Documents.TakeBack(ctx, out.ImportID, documents.ChangedRemove); err == nil && r.Changed() {
		t.Fatalf("second TakeBack after delete mutated store: %+v", r)
	}
	if _, err := host.Kernel.Undo(ctx, rmReceipt); err != nil {
		t.Fatalf("Undo Remove savings: %v", err)
	}
	if _, err := host.Accounts.Details(ctx, "savings", 3); err != nil {
		t.Fatalf("Details after Undo Remove savings: %v", err)
	}
}
