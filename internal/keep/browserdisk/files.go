// SPDX-License-Identifier: MIT

//go:build js && wasm

package browserdisk

import (
	"context"
	"time"

	"github.com/monstercameron/CashFlux/internal/artifactstore"
	"github.com/monstercameron/CashFlux/internal/atrest"
	"github.com/monstercameron/CashFlux/internal/browserstore"
)

// OpenFiles opens the browser's lasting encrypted file store alongside the household.
// Contents are sealed with the same workspace key as browserstore, and NamedElsewhere
// checks every saved household, backup, journal, parked workspace, and recovery copy on
// the device so stray-file cleanup never drops a referenced file.
func OpenFiles(now func() time.Time) (*artifactstore.Files, error) {
	disk, err := artifactstore.OpenBrowserDisk()
	if err != nil {
		return nil, err
	}
	return artifactstore.NewFiles(disk, browserstore.LocalArtifactCipher{}, now, namedElsewhere), nil
}

// namedElsewhere reads every persisted record under cashflux: in one authenticated
// snapshot and checks which of ids are mentioned. Any unreadable or still-encrypted
// record fails the check so nothing is deleted when it cannot be sure.
func namedElsewhere(ctx context.Context, ids []string) (map[string]bool, error) {
	if err := browserstore.InitError(); err != nil {
		return nil, err
	}
	if browserstore.Locked() {
		return nil, atrest.ErrLocked
	}
	snap, err := browserstore.ReadSecureSnapshotContext(ctx, nil, []string{"cashflux:"})
	if err != nil {
		return nil, err
	}
	return artifactstore.NamedIn(snap.Values, snap.Errors, ids)
}
