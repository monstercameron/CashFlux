// SPDX-License-Identifier: MIT

package artifacts_test

import (
	"errors"
	"reflect"
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/artifacts"
)

func TestEmptyHouseholdContract(t *testing.T) {
	f, _, api := start(t)
	ctx := t.Context()

	got := page(t, api, artifacts.View{})
	if !got.CanEdit || got.Opening != (artifacts.Opening{}) || got.Found != 0 || got.Left != 0 || len(got.Groups) != 0 || len(got.Alerts) != 0 {
		t.Fatalf("empty page: %+v", got)
	}
	if _, err := api.File(ctx, "missing"); !errors.Is(err, kernel.ErrNotFound) {
		t.Errorf("File on empty household: %v", err)
	}
	if _, err := api.Contents(ctx, "missing"); !errors.Is(err, kernel.ErrNotFound) {
		t.Errorf("Contents on empty household: %v", err)
	}
	targets, err := api.Targets(ctx, "")
	if err != nil || len(targets.Transactions) != 0 || len(targets.Accounts) != 0 {
		t.Errorf("Targets on empty household: %+v, %v", targets, err)
	}
	if _, err := api.Targets(ctx, "missing"); !errors.Is(err, kernel.ErrNotFound) {
		t.Errorf("Targets(missing) on empty household: %v", err)
	}

	before := f.Store.Dump()
	added := add(t, api, "a", "lease.pdf", "application/pdf", pdfText)
	if _, err := f.Undo(ctx, added); err != nil || !reflect.DeepEqual(f.Store.Dump(), before) {
		t.Fatalf("undo Add on empty household: %v", err)
	}

	to := artifacts.Target{Kind: artifacts.ForAccount, RecordID: "acc"}
	missing := map[string]error{}
	_, missing["Restore"] = api.Restore(ctx, "missing", artifacts.Upload{Name: "a.pdf", Data: []byte(pdfText)})
	_, missing["Rename"] = api.Rename(ctx, "missing", "New", "")
	_, missing["Attach"] = api.Attach(ctx, "missing", to)
	_, missing["AttachAll"] = api.AttachAll(ctx, []string{"missing"}, to)
	_, missing["Detach"] = api.Detach(ctx, "missing", to)
	_, missing["Remove"] = api.Remove(ctx, []string{"missing"})
	_, missing["RemoveUsed"] = api.RemoveUsed(ctx, "missing", nil)
	for name, err := range missing {
		if !errors.Is(err, kernel.ErrNotFound) {
			t.Errorf("%s on empty household: got %v, want ErrNotFound", name, err)
		}
	}

	if stray, err := api.Stray(ctx); err != nil || len(stray) != 0 {
		t.Errorf("Stray on empty household: %+v, %v", stray, err)
	}
	if _, err := api.StrayContents(ctx, "missing"); !errors.Is(err, kernel.ErrNotFound) {
		t.Errorf("StrayContents on empty household: %v", err)
	}
	if err := api.DropStray(ctx, nil); err != nil {
		t.Errorf("DropStray(nil) on empty household: %v", err)
	}
}

func TestViewerQueriesAndAttachAll(t *testing.T) {
	f, _, api := start(t)
	household(t, f)
	ctx := t.Context()

	add(t, api, "a", "lease.pdf", "application/pdf", pdfText)
	add(t, api, "b", "receipt.png", "image/png", pngText)
	shared := artifacts.Target{Kind: artifacts.ForAccount, RecordID: "ours"}
	if _, err := api.Attach(ctx, "a", shared); err != nil {
		t.Fatalf("attach: %v", err)
	}

	f.Identity.Become(domain.RoleViewer)

	got := file(t, api, "a")
	if len(got.Uses) != 1 || got.CanRemove || got.CanRemoveUsed || got.CanImport || got.Uses[0].CanDetach {
		t.Errorf("viewer File permissions: %+v", got)
	}
	contents, err := api.Contents(ctx, "a")
	if err != nil || string(contents.Data) != pdfText {
		t.Errorf("viewer Contents: %+v, %v", contents, err)
	}
	targets, err := api.Targets(ctx, "b")
	if err != nil || len(targets.Accounts) != 1 || targets.Accounts[0].ID != "ours" {
		t.Errorf("viewer Targets: %+v, %v", targets, err)
	}

	before := f.Store.Dump()
	if _, err := api.AttachAll(ctx, []string{"b"}, shared); !errors.Is(err, kernel.ErrForbidden) {
		t.Errorf("viewer AttachAll: got %v, want ErrForbidden", err)
	}
	if !reflect.DeepEqual(f.Store.Dump(), before) {
		t.Error("viewer AttachAll modified store")
	}
}

func TestMissingCommandUndos(t *testing.T) {
	f, files, api := start(t)
	household(t, f)
	ctx := t.Context()

	beforeAdd := f.Store.Dump()
	solo := add(t, api, "solo", "solo.pdf", "application/pdf", pdfText)
	if _, err := f.Undo(ctx, solo); err != nil || !reflect.DeepEqual(f.Store.Dump(), beforeAdd) {
		t.Fatalf("undo standalone Add: %v", err)
	}

	add(t, api, "a", "lease.pdf", "application/pdf", pdfText)

	beforeRename := f.Store.Dump()
	renamed, err := api.Rename(ctx, "a", "March lease", file(t, api, "a").Stamp)
	if err != nil || file(t, api, "a").Name != "March lease" {
		t.Fatalf("Rename: %v", err)
	}
	if _, err := f.Undo(ctx, renamed); err != nil || !reflect.DeepEqual(f.Store.Dump(), beforeRename) {
		t.Fatalf("undo Rename: %v", err)
	}

	to := artifacts.Target{Kind: artifacts.ForTransaction, RecordID: "pay-mine"}
	beforeAttach := f.Store.Dump()
	attached, err := api.Attach(ctx, "a", to)
	if err != nil || len(file(t, api, "a").Uses) != 1 {
		t.Fatalf("Attach: %v", err)
	}
	if _, err := f.Undo(ctx, attached); err != nil || !reflect.DeepEqual(f.Store.Dump(), beforeAttach) {
		t.Fatalf("undo Attach: %v", err)
	}

	if _, err := api.Attach(ctx, "a", to); err != nil {
		t.Fatalf("re-attach: %v", err)
	}
	beforeDetach := f.Store.Dump()
	detached, err := api.Detach(ctx, "a", to)
	if err != nil || len(file(t, api, "a").Uses) != 0 {
		t.Fatalf("Detach: %v", err)
	}
	if _, err := f.Undo(ctx, detached); err != nil || !reflect.DeepEqual(f.Store.Dump(), beforeDetach) {
		t.Fatalf("undo Detach: %v", err)
	}

	add(t, api, "lost", "lost.pdf", "application/pdf", pdfText)
	files.Lose("lost")
	restored, err := api.Restore(ctx, "lost", artifacts.Upload{Name: "restored.pdf", Data: []byte("%PDF-1.7 new")})
	if err != nil || restored.Final != artifacts.FinalRestore {
		t.Fatalf("Restore: %+v, %v", restored, err)
	}
	if _, err := f.Undo(ctx, restored); err == nil {
		t.Fatal("Restore allowed undo")
	} else {
		wantProblem(t, err, artifacts.FinalRestore)
	}
}

func TestCommitErrorsLeaveStoreUnchanged(t *testing.T) {
	f, files, api := start(t)
	household(t, f)
	ctx := t.Context()

	add(t, api, "a", "lease.pdf", "application/pdf", pdfText)
	add(t, api, "b", "receipt.png", "image/png", pngText)
	add(t, api, "lost", "lost.pdf", "application/pdf", pdfText)
	to := artifacts.Target{Kind: artifacts.ForTransaction, RecordID: "pay-mine"}
	if _, err := api.Attach(ctx, "a", to); err != nil {
		t.Fatalf("attach: %v", err)
	}
	files.Lose("lost")
	stamp := file(t, api, "b").Stamp

	diskFull := errors.New("disk full")
	before := f.Store.Dump()
	f.Store.FailCommits(diskFull)

	errs := map[string]error{}
	_, errs["Add"] = api.Add(ctx, artifacts.Draft{FileID: "c", Upload: artifacts.Upload{Name: "c.pdf", Data: []byte(pdfText)}})
	_, errs["Restore"] = api.Restore(ctx, "lost", artifacts.Upload{Name: "lost.pdf", Data: []byte("%PDF-1.7 fixed")})
	_, errs["Rename"] = api.Rename(ctx, "b", "Other", stamp)
	_, errs["Attach"] = api.Attach(ctx, "b", to)
	_, errs["AttachAll"] = api.AttachAll(ctx, []string{"b"}, to)
	_, errs["Detach"] = api.Detach(ctx, "a", to)
	_, errs["Remove"] = api.Remove(ctx, []string{"b"})
	_, errs["RemoveUsed"] = api.RemoveUsed(ctx, "a", []artifacts.Target{to})

	f.Store.FailCommits(nil)

	for name, err := range errs {
		if !errors.Is(err, diskFull) {
			t.Errorf("%s commit error: got %v, want diskFull", name, err)
		}
	}
	if !reflect.DeepEqual(f.Store.Dump(), before) {
		t.Error("failed commits modified store")
	}
}

func TestQueryErrorsOnDamagedRecords(t *testing.T) {
	f, _, api := start(t)
	ctx := t.Context()
	f.Unreadable("damaged records stop artifact queries")

	f.Store.Write(t, kernel.Artifacts.Table(), "broken", "{")
	if _, err := api.Page(ctx, artifacts.View{}); err == nil {
		t.Error("Page ignored damaged artifact record")
	}
	if _, err := api.File(ctx, "broken"); err == nil {
		t.Error("File ignored damaged artifact record")
	}
	if _, err := api.Contents(ctx, "broken"); err == nil {
		t.Error("Contents ignored damaged artifact record")
	}
	if _, err := api.Targets(ctx, "broken"); err == nil {
		t.Error("Targets(broken) ignored damaged artifact record")
	}

	f.Store.Write(t, kernel.Accounts.Table(), "broken-acc", "{")
	if _, err := api.Targets(ctx, ""); err == nil {
		t.Error("Targets(\"\") ignored damaged account record")
	}
}
