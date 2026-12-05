// SPDX-License-Identifier: MIT

package appstate

import (
	"bytes"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/artifacts"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/store"
)

func TestSQLiteRecoveryPreservesRecordsAndReportsUnavailableFiles(t *testing.T) {
	a := newApp(t, false)
	blobs := newMemBlobStore()
	a.SetBlobStore(blobs)
	if err := a.PutAccount(domain.Account{ID: "checking", Name: "Checking", Currency: "USD", Type: domain.TypeChecking, Class: domain.ClassAsset, OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared}); err != nil {
		t.Fatal(err)
	}
	if err := a.PutTransaction(domain.Transaction{ID: "transaction", AccountID: "checking", Date: time.Date(2026, 10, 1, 0, 0, 0, 0, time.UTC), Desc: "Recovery fixture", Amount: money.New(-1234, "USD"), Payee: "Recovery fixture"}); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"available", "missing", "short"} {
		file, err := a.StoreBlobForArtifact(domain.Artifact{
			ID: id, Name: id + ".pdf", Kind: artifacts.KindPDF,
			MIME: "application/pdf", Bytes: []byte("original PDF"), Size: len("original PDF"),
		})
		if err != nil {
			t.Fatal(err)
		}
		if err := a.PutArtifact(file); err != nil {
			t.Fatal(err)
		}
	}
	if err := blobs.Delete("missing"); err != nil {
		t.Fatal(err)
	}
	if err := blobs.Put("short", "application/pdf", []byte("short")); err != nil {
		t.Fatal(err)
	}
	if _, err := a.ExportSQLite(); err == nil {
		t.Fatal("complete export accepted unavailable attachments")
	}
	data, missing, err := a.ExportSQLiteRecovery()
	if err != nil {
		t.Fatal(err)
	}
	if len(missing) != 2 {
		t.Fatalf("missing files = %v, want two", missing)
	}
	ds, err := store.ImportSQLiteFile(data)
	if err != nil {
		t.Fatal(err)
	}
	var manifest []RecoveryMissingFile
	if err := json.Unmarshal([]byte(ds.KV[RecoveryMissingFilesKey]), &manifest); err != nil || len(manifest) != 2 {
		t.Fatalf("missing-file manifest = %q, err = %v", ds.KV[RecoveryMissingFilesKey], err)
	}
	if len(ds.Artifacts) != 3 {
		t.Fatalf("recovery export retained %d artifact records, want 3", len(ds.Artifacts))
	}
	if len(ds.Accounts) != 1 || len(ds.Transactions) != 1 || ds.Transactions[0].ID != "transaction" {
		t.Fatal("recovery export lost financial records")
	}
	for _, file := range ds.Artifacts {
		if file.ID == "available" && !bytes.Equal(file.Bytes, []byte("original PDF")) {
			t.Fatal("available attachment was not preserved")
		}
		if (file.ID == "missing" || file.ID == "short") && (len(file.Bytes) != 0 || file.Size != len("original PDF")) {
			t.Fatalf("unavailable file metadata changed: %+v", file)
		}
	}
	restored := newApp(t, false)
	restored.SetBlobStore(newMemBlobStore())
	if err := restored.ImportSQLite(data); err != nil {
		t.Fatalf("restore recovery database: %v", err)
	}
	if _, ok := restored.TransactionByID("transaction"); !ok {
		t.Fatal("recovery import lost the transaction")
	}
	if _, restoredMissing, err := restored.ExportSQLiteRecovery(); err != nil || len(restoredMissing) != 2 {
		t.Fatalf("restored missing attachments = %v, err = %v", restoredMissing, err)
	}
	if _, err := a.ExportSQLite(); err == nil {
		t.Fatal("recovery export changed the live store or its strict export policy")
	}

	// #106: UnavailableArtifacts surfaces missing files before backup, and
	// RestoreArtifactBytes restores them in place without deleting the record.
	unavail := a.UnavailableArtifacts()
	if len(unavail) != 2 {
		t.Fatalf("UnavailableArtifacts = %+v, want 2 missing attachments", unavail)
	}
	for _, m := range unavail {
		if err := a.RestoreArtifactBytes(m.ID, []byte("restored PDF")); err != nil {
			t.Fatalf("RestoreArtifactBytes(%s): %v", m.ID, err)
		}
	}
	if after := a.UnavailableArtifacts(); len(after) != 0 {
		t.Fatalf("after restore, UnavailableArtifacts = %+v, want 0", after)
	}
	if _, err := a.ExportSQLite(); err != nil {
		t.Fatalf("full ExportSQLite after RestoreArtifactBytes failed: %v", err)
	}
}

func TestSQLiteExportRecoversMissingFileWithoutChangingLiveStore(t *testing.T) {
	a := newApp(t, false)
	blobs := newMemBlobStore()
	a.SetBlobStore(blobs)
	want := []byte("verified PDF")
	file, err := a.StoreBlobForArtifact(domain.Artifact{ID: "missing", Name: "statement.pdf", Kind: artifacts.KindPDF, MIME: "application/pdf", Bytes: want, Size: len(want)})
	if err != nil {
		t.Fatal(err)
	}
	if err := a.PutArtifact(file); err != nil {
		t.Fatal(err)
	}
	if err := blobs.Delete(file.ID); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name    string
		resolve func(domain.Artifact) ([]byte, error)
	}{
		{"unavailable", func(domain.Artifact) ([]byte, error) { return nil, errors.New("unavailable") }},
		{"truncated", func(domain.Artifact) ([]byte, error) { return want[:2], nil }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := a.ExportSQLiteWithResolver(tc.resolve); err == nil {
				t.Fatal("incomplete file was accepted")
			}
		})
	}
	data, err := a.ExportSQLiteWithResolver(func(art domain.Artifact) ([]byte, error) {
		if art.ID != file.ID {
			t.Fatalf("resolved wrong file: %q", art.ID)
		}
		return want, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	ds, err := store.ImportSQLiteFile(data)
	if err != nil {
		t.Fatal(err)
	}
	if len(ds.Artifacts) != 1 || !bytes.Equal(ds.Artifacts[0].Bytes, want) {
		t.Fatal("verified file not included in complete export")
	}
	if _, err := a.ExportSQLite(); err == nil {
		t.Fatal("export unexpectedly changed the live attachment store")
	}
	snapshot, err := a.ExportJSONRedacted()
	if err != nil {
		t.Fatal(err)
	}
	complete, err := a.CompleteArtifactSnapshotWithResolver(snapshot, func(art domain.Artifact) ([]byte, error) { return want, nil })
	if err != nil {
		t.Fatal(err)
	}
	parsed, err := store.Import(complete)
	if err != nil || len(parsed.Artifacts) != 1 || !bytes.Equal(parsed.Artifacts[0].Bytes, want) {
		t.Fatalf("verified file missing from sync snapshot: %v", err)
	}
	if _, err := a.CompleteArtifactSnapshot(snapshot); err == nil {
		t.Fatal("sync recovery unexpectedly modified the live store")
	}
}
