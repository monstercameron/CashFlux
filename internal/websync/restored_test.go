// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package websync_test

import (
	"testing"

	"github.com/monstercameron/CashFlux/internal/kernel/settings"
)

// TestAQuestionAfterABackupSaysSo: one device goes back to a backup while the other one has changes that are not
// sent. Whoever is asked reads which device it was and how old the backup is.
func TestAQuestionAfterABackupSaysSo(t *testing.T) {
	for name, here := range map[string]bool{"on the other device": false, "on this device": true} {
		t.Run(name, func(t *testing.T) {
			back, other := syncedWith(t, newRealSyncServer(t, true), realPasscode)
			file, err := back.dev.Backup(t.Context(), "")
			if err != nil {
				t.Fatal(err)
			}
			record(t, back, "acc-late", "Late")
			syncs(t, back, other)
			in, err := back.dev.Read(t.Context(), "backup.json", file.Data, "")
			if err != nil {
				t.Fatal(err)
			}
			if _, err := back.dev.Accept(t.Context(), in.ID); err != nil {
				t.Fatal(err)
			}
			record(t, other, "acc-late", "Later")
			first, asks := back, other
			if here {
				first, asks = other, back
			}
			syncs(t, first)
			_ = asks.syncer.SyncNow(t.Context()) // it stops with the question
			got, err := asks.syncer.Conflict(t.Context())
			if err != nil || got.ID == "" {
				t.Fatalf("no question: %+v, %v", got, err)
			}
			r := got.Restored
			if r.At.IsZero() || !r.Made.Equal(in.Made) || r.Here != here {
				t.Errorf("got %+v, want the backup of %v, here %v", r, in.Made, here)
			}
			for _, d := range got.Differences {
				if d.Record == "other" || d.Name == "Other saved settings" {
					t.Errorf("the note itself is a difference: %+v", d)
				}
			}
			if err := asks.syncer.Resolve(t.Context(), got.ID, settings.ResolveCombine); err != nil {
				t.Fatal(err)
			}
		})
	}
}
