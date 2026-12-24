// SPDX-License-Identifier: MIT

package backupcheck_test

import (
	"errors"
	"fmt"
	"testing"

	"github.com/monstercameron/CashFlux/internal/backup"
	"github.com/monstercameron/CashFlux/internal/backupcheck"
	"github.com/monstercameron/CashFlux/internal/store"
)

func TestReadRefusesNewerVersions(t *testing.T) {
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
			_, err := backupcheck.Read([]byte(raw))
			if !errors.Is(err, backup.ErrNewer) || !errors.Is(err, backupcheck.ErrNewer) {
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
		_, err = backupcheck.Read(blob)
		if !errors.Is(err, store.ErrNewer) || !errors.Is(err, backupcheck.ErrNewer) {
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
		_, err = backupcheck.Read(blob)
		if !errors.Is(err, store.ErrNewer) || !errors.Is(err, backupcheck.ErrNewer) {
			t.Fatalf("err = %v, want store.ErrNewer", err)
		}
	})

	t.Run("damaged backup is not newer", func(t *testing.T) {
		_, err := backupcheck.Read([]byte(`not json`))
		if err == nil {
			t.Fatal("expected error for invalid JSON")
		}
		if errors.Is(err, backupcheck.ErrNewer) {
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
		env, err := backupcheck.Read(blob)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if len(env.Datasets) != 1 {
			t.Fatalf("got %d datasets, want 1", len(env.Datasets))
		}
	})
}
