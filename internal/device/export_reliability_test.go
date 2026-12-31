// SPDX-License-Identifier: MIT

package device

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/csv"
	"encoding/hex"
	"errors"
	"io"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/appstate"
	"github.com/monstercameron/CashFlux/internal/artifacts"
	"github.com/monstercameron/CashFlux/internal/artifactstore"
	"github.com/monstercameron/CashFlux/internal/backup"
	"github.com/monstercameron/CashFlux/internal/docfile"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/settings"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/store"
)

type countingFiles struct {
	kernel.Files
	gets atomic.Int64
}

func (c *countingFiles) Get(ctx context.Context, id string) (kernel.FileContents, error) {
	c.gets.Add(1)
	return c.Files.Get(ctx, id)
}

func newReliabilityDevice(t *testing.T, files kernel.Files) (*Device, *appstate.App) {
	t.Helper()
	app, err := appstate.New(io.Discard, false)
	if err != nil {
		t.Fatal(err)
	}
	acct := domain.Account{
		ID: "checking", Name: "Checking", OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared,
		Currency: "USD", Class: domain.ClassAsset, Type: domain.TypeChecking, OpeningBalance: money.New(1000, "USD"),
	}
	if err := app.PutAccount(acct); err != nil {
		t.Fatal(err)
	}
	tx := domain.Transaction{
		ID: "tx-1", AccountID: "checking", Desc: "Groceries",
		Date: time.Date(2026, 4, 10, 0, 0, 0, 0, time.UTC), Amount: money.New(-4250, "USD"),
	}
	if err := app.PutTransaction(tx); err != nil {
		t.Fatal(err)
	}
	return New(app, Options{Files: files}), app
}

func assertTooLarge(t *testing.T, label string, err error) {
	t.Helper()
	var inv *kernel.InvalidError
	if !errors.As(err, &inv) || len(inv.Problems) != 1 {
		t.Fatalf("%s: got %v, want *kernel.InvalidError with %s", label, err, settings.ProblemTooLarge)
	}
	p := inv.Problems[0]
	if p.Code != settings.ProblemTooLarge || p.Field != "" {
		t.Fatalf("%s: got problem %+v, want field \"\" code %s", label, p, settings.ProblemTooLarge)
	}
	if len(p.Args) != 1 || p.Args[0] != largest/docfile.MB {
		t.Fatalf("%s: got args %v, want [%d]", label, p.Args, largest/docfile.MB)
	}
}

func TestOversizedBackupAndExportsRejected(t *testing.T) {
	ctx := t.Context()
	d, app := newReliabilityDevice(t, nil)

	// Record an initial backup timestamp so we can prove failed backups leave it intact.
	first, err := d.Backup(ctx, "")
	if err != nil {
		t.Fatal(err)
	}
	if err := d.Handed(ctx, first.ID); err != nil {
		t.Fatal(err)
	}
	beforeSafety, err := d.Safety(ctx)
	if err != nil {
		t.Fatal(err)
	}
	beforeRaw, _ := app.GetSettingKV(lastBackupKey)

	// Measure the steady-state backup size after lastBackupAt is already recorded.
	baseline, err := d.Backup(ctx, "")
	if err != nil {
		t.Fatal(err)
	}
	delete(d.handed, baseline.ID)

	origLimit := maxExportBytes
	t.Cleanup(func() { maxExportBytes = origLimit })

	// Exact boundary: plain backup equals limit and succeeds; encrypted backup exceeds limit
	// because sealing adds envelope and base64 overhead.
	maxExportBytes = len(baseline.Data)
	exact, err := d.Backup(ctx, "")
	if err != nil {
		t.Fatalf("plain backup at exact limit failed: %v", err)
	}
	delete(d.handed, exact.ID)

	_, err = d.Backup(ctx, "correct horse battery")
	assertTooLarge(t, "encrypted backup over exact plain limit", err)
	if len(d.handed) != 0 {
		t.Fatalf("encrypted backup registered pending handoff: %v", d.handed)
	}

	// Plain backup one byte below its exact size is rejected without registering a handoff.
	maxExportBytes = len(baseline.Data) - 1
	_, err = d.Backup(ctx, "")
	assertTooLarge(t, "plain backup one byte over limit", err)

	// Limit below every restorable format: backup, JSON, SQLite, and workspace file all fail.
	maxExportBytes = 100
	for _, tc := range []struct {
		name string
		run  func() (settings.File, error)
	}{
		{"plain backup", func() (settings.File, error) { return d.Backup(ctx, "") }},
		{"export json", func() (settings.File, error) { return d.Export(ctx, settings.ExportJSON) }},
		{"export sqlite", func() (settings.File, error) { return d.Export(ctx, settings.ExportSQLite) }},
		{"book file", func() (settings.File, error) { return d.BookFile(ctx, firstBookID) }},
	} {
		_, err := tc.run()
		assertTooLarge(t, tc.name, err)
	}

	if len(d.handed) != 0 {
		t.Fatalf("oversized backup registered pending handoff: %v", d.handed)
	}
	afterSafety, err := d.Safety(ctx)
	if err != nil {
		t.Fatal(err)
	}
	afterRaw, _ := app.GetSettingKV(lastBackupKey)
	if !afterSafety.Backup.At.Equal(beforeSafety.Backup.At) || afterRaw != beforeRaw {
		t.Fatalf("last backup changed: safety %v -> %v, kv %q -> %q", beforeSafety.Backup.At, afterSafety.Backup.At, beforeRaw, afterRaw)
	}

	// Non-restorable CSV export is not rejected by the restore limit.
	if _, err := d.Export(ctx, settings.ExportAllCSV); err != nil {
		t.Fatalf("ExportAllCSV should not be blocked by maxExportBytes: %v", err)
	}
}

func TestFillVerifiesArtifactSHA256Digest(t *testing.T) {
	ctx := t.Context()
	good := []byte("good-receipt-bytes!")
	tampered := []byte("EVIL-receipt-bytes!")
	if len(good) != len(tampered) {
		t.Fatal("test fixture requires same-size good and tampered blobs")
	}
	sum := sha256.Sum256(good)
	rawHex := hex.EncodeToString(sum[:])

	files := artifactstore.NewMemoryFiles(time.Now)
	d, app := newReliabilityDevice(t, files)

	entries := []struct {
		art  domain.Artifact
		blob []byte
		want bool // true = embedded, false = rejected into Left
	}{
		{
			art:  domain.Artifact{ID: "raw-good", Name: "Raw good", Kind: artifacts.KindImage, MIME: "image/png", Size: len(good), Digest: rawHex},
			blob: good, want: true,
		},
		{
			art:  domain.Artifact{ID: "raw-bad", Name: "Raw tampered", Kind: artifacts.KindImage, MIME: "image/png", Size: len(tampered), Digest: rawHex},
			blob: tampered, want: false,
		},
		{
			art:  domain.Artifact{ID: "prefixed-good", Name: "Prefixed good", Kind: artifacts.KindImage, MIME: "image/png", Size: len(good), Digest: "sha256:" + rawHex},
			blob: good, want: true,
		},
		{
			art:  domain.Artifact{ID: "prefixed-bad", Name: "Prefixed tampered", Kind: artifacts.KindImage, MIME: "image/png", Size: len(tampered), Digest: "SHA256:" + strings.ToUpper(rawHex)},
			blob: tampered, want: false,
		},
		{
			art:  domain.Artifact{ID: "legacy-short", Name: "Legacy short", Kind: artifacts.KindImage, MIME: "image/png", Size: len(tampered), Digest: "legacy-a"},
			blob: tampered, want: true,
		},
		{
			art:  domain.Artifact{ID: "no-digest", Name: "No digest", Kind: artifacts.KindImage, MIME: "image/png", Size: len(good), Digest: ""},
			blob: good, want: true,
		},
		{
			art:  domain.Artifact{ID: "unsupported-prefix", Name: "Unsupported prefix", Kind: artifacts.KindImage, MIME: "image/png", Size: len(good), Digest: "sha256:not-hex"},
			blob: good, want: true,
		},
	}

	for _, e := range entries {
		if err := app.Store().PutArtifact(e.art); err != nil {
			t.Fatal(err)
		}
		if err := files.Put(ctx, kernel.FileContents{ID: e.art.ID, MIME: e.art.MIME, Data: e.blob}); err != nil {
			t.Fatal(err)
		}
	}

	out, err := d.Backup(ctx, "")
	if err != nil {
		t.Fatal(err)
	}
	wantLeft := []string{"Prefixed tampered", "Raw tampered"}
	if gotLeft := slices.Sorted(slices.Values(out.Left)); !slices.Equal(gotLeft, wantLeft) {
		t.Errorf("Left = %v, want %v", gotLeft, wantLeft)
	}

	env, err := backup.UnmarshalEnvelope(out.Data)
	if err != nil {
		t.Fatal(err)
	}
	ds, err := store.Import([]byte(env.Datasets[0]))
	if err != nil {
		t.Fatal(err)
	}
	byID := make(map[string]domain.Artifact, len(ds.Artifacts))
	for _, a := range ds.Artifacts {
		byID[a.ID] = a
	}
	for _, e := range entries {
		got := byID[e.art.ID]
		if e.want && !bytes.Equal(got.Bytes, e.blob) {
			t.Errorf("%s: expected bytes to be embedded, got len=%d", e.art.ID, len(got.Bytes))
		}
		if !e.want && len(got.Bytes) != 0 {
			t.Errorf("%s: expected tampered bytes to be withheld, got %q", e.art.ID, got.Bytes)
		}
	}

	findings, err := d.Checks(ctx)
	if err != nil {
		t.Fatal(err)
	}
	var badIDs []string
	for _, f := range findings {
		if f.Kind == settings.FindingNoFile {
			badIDs = append(badIDs, f.ID)
		}
	}
	slices.Sort(badIDs)
	if want := []string{"file:prefixed-bad", "file:raw-bad"}; !slices.Equal(badIDs, want) {
		t.Errorf("Checks FindingNoFile IDs = %v, want %v", badIDs, want)
	}
}

func TestCSVExportsSkipExternalFileReads(t *testing.T) {
	ctx := t.Context()
	files := &countingFiles{Files: artifactstore.NewMemoryFiles(time.Now)}
	d, app := newReliabilityDevice(t, files)

	data := []byte("receipt-bytes")
	sum := sha256.Sum256(data)
	for _, art := range []domain.Artifact{
		{ID: "present", Name: "Present receipt", Kind: artifacts.KindImage, MIME: "image/png", Size: len(data), Digest: hex.EncodeToString(sum[:])},
		{ID: "missing", Name: "Missing receipt", Kind: artifacts.KindImage, MIME: "image/png", Size: 10, Digest: "deadbeef"},
	} {
		if err := app.Store().PutArtifact(art); err != nil {
			t.Fatal(err)
		}
	}
	if err := files.Put(ctx, kernel.FileContents{ID: "present", MIME: "image/png", Data: data}); err != nil {
		t.Fatal(err)
	}

	// ExportAllCSV must not read any external attachment bytes or report Left.
	files.gets.Store(0)
	allCSV, err := d.Export(ctx, settings.ExportAllCSV)
	if err != nil {
		t.Fatal(err)
	}
	if got := files.gets.Load(); got != 0 {
		t.Errorf("ExportAllCSV made %d file-store Get calls, want 0", got)
	}
	if len(allCSV.Left) != 0 {
		t.Errorf("ExportAllCSV Left = %v, want empty", allCSV.Left)
	}
	zr, err := zip.NewReader(bytes.NewReader(allCSV.Data), int64(len(allCSV.Data)))
	if err != nil {
		t.Fatalf("ExportAllCSV did not return valid zip: %v", err)
	}
	names := make(map[string]bool, len(zr.File))
	for _, f := range zr.File {
		names[f.Name] = true
	}
	if !names["transactions.csv"] || !names["artifacts.csv"] {
		t.Errorf("ExportAllCSV zip missing expected sheets, got %v", names)
	}

	// ExportTransactions must not read any external attachment bytes or report Left.
	files.gets.Store(0)
	txCSV, err := d.Export(ctx, settings.ExportTransactions)
	if err != nil {
		t.Fatal(err)
	}
	if got := files.gets.Load(); got != 0 {
		t.Errorf("ExportTransactions made %d file-store Get calls, want 0", got)
	}
	if len(txCSV.Left) != 0 {
		t.Errorf("ExportTransactions Left = %v, want empty", txCSV.Left)
	}
	rows, err := csv.NewReader(bytes.NewReader(txCSV.Data)).ReadAll()
	if err != nil || len(rows) < 2 {
		t.Fatalf("ExportTransactions returned invalid CSV: rows=%d err=%v", len(rows), err)
	}
}
