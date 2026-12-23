// SPDX-License-Identifier: MIT

package app

import (
	"errors"
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/monstercameron/CashFlux/internal/backup"
	"github.com/monstercameron/CashFlux/internal/i18n"
	"github.com/monstercameron/CashFlux/internal/store"
)

func TestParseBackupForRestoreRefusesNewerVersions(t *testing.T) {
	currentDS, err := store.Export(store.EmptyDataset())
	if err != nil {
		t.Fatalf("export empty dataset: %v", err)
	}
	newerVersion := store.SchemaVersion + 1
	newerDS := fmt.Sprintf(`{"schemaVersion":%d,"accounts":"future-shape"}`, newerVersion)

	t.Run("newer outer envelope", func(t *testing.T) {
		for _, raw := range []string{
			fmt.Sprintf(`{"schemaVersion":%d,"datasets":[]}`, backup.EnvelopeSchemaVersion+1),
			fmt.Sprintf(`{"schemaVersion":%d,"datasets":{"reshaped":true}}`, backup.EnvelopeSchemaVersion+1),
		} {
			_, err := parseBackupForRestore([]byte(raw))
			if !errors.Is(err, backup.ErrNewer) || !isNewerBackupErr(err) {
				t.Fatalf("raw=%s: err = %v, want backup.ErrNewer", raw, err)
			}
		}
	})

	t.Run("newer single household inside current envelope", func(t *testing.T) {
		blob, err := backup.MarshalEnvelope(backup.Envelope{
			Datasets: []string{newerDS},
		})
		if err != nil {
			t.Fatal(err)
		}
		_, err = parseBackupForRestore(blob)
		if !errors.Is(err, store.ErrNewer) || !isNewerBackupErr(err) {
			t.Fatalf("err = %v, want store.ErrNewer", err)
		}
	})

	t.Run("newer secondary workspace in multi-workspace backup", func(t *testing.T) {
		blob, err := backup.MarshalEnvelope(backup.Envelope{
			Datasets:          []string{string(currentDS), newerDS},
			WorkspaceRegistry: `{"activeId":"w1","workspaces":[{"id":"w1","name":"Home"},{"id":"w2","name":"Newer"}]}`,
		})
		if err != nil {
			t.Fatal(err)
		}
		_, err = parseBackupForRestore(blob)
		if !errors.Is(err, store.ErrNewer) || !isNewerBackupErr(err) {
			t.Fatalf("err = %v, want store.ErrNewer", err)
		}
	})

	t.Run("damaged backup is not newer", func(t *testing.T) {
		_, err := parseBackupForRestore([]byte(`not json`))
		if err == nil {
			t.Fatal("expected error for invalid JSON")
		}
		if isNewerBackupErr(err) {
			t.Fatalf("invalid JSON should not be flagged as newer: %v", err)
		}
	})

	t.Run("current backup accepted", func(t *testing.T) {
		blob, err := backup.MarshalEnvelope(backup.Envelope{
			Datasets: []string{string(currentDS)},
		})
		if err != nil {
			t.Fatal(err)
		}
		env, err := parseBackupForRestore(blob)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if len(env.Datasets) != 1 {
			t.Fatalf("got %d datasets, want 1", len(env.Datasets))
		}
	})
}

func TestBackupRestoreNewerCopyAndPreConfirmOrder(t *testing.T) {
	msg := i18n.DefaultBundle().T(i18n.English, "backup.restoreNewer")
	if msg == "" || msg == "backup.restoreNewer" {
		t.Fatalf("missing backup.restoreNewer copy: %q", msg)
	}
	lower := strings.ToLower(msg)
	if !strings.Contains(lower, "newer version") || !strings.Contains(lower, "update") {
		t.Fatalf("backup.restoreNewer = %q, want mention of newer version and update", msg)
	}

	src, err := os.ReadFile("backupencrypted.go")
	if err != nil {
		t.Fatalf("read backupencrypted.go: %v", err)
	}
	text := string(src)
	fnIdx := strings.Index(text, "func applyPlainBackup(")
	if fnIdx < 0 {
		t.Fatal("applyPlainBackup not found")
	}
	body := text[fnIdx:]
	checkIdx := strings.Index(body, "parseBackupForRestore(")
	confirmIdx := strings.Index(body, "confirmModal(")
	if checkIdx < 0 || confirmIdx < 0 || checkIdx >= confirmIdx {
		t.Fatalf("applyPlainBackup must call parseBackupForRestore before confirmModal (checkIdx=%d, confirmIdx=%d)", checkIdx, confirmIdx)
	}
}
