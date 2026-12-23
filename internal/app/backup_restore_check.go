// SPDX-License-Identifier: MIT

package app

import (
	"errors"

	"github.com/monstercameron/CashFlux/internal/backup"
	"github.com/monstercameron/CashFlux/internal/store"
)

// parseBackupForRestore parses a full-backup envelope and validates every household
// inside it before the person is asked to confirm replacing their data.
// When the envelope or any household was written by a newer version of CashFlux,
// isNewerBackupErr(err) reports true so the caller can explain that an update is
// needed instead of showing a destructive confirm modal or claiming the file is corrupt.
func parseBackupForRestore(data []byte) (backup.Envelope, error) {
	env, err := backup.UnmarshalEnvelope(data)
	if err != nil {
		return backup.Envelope{}, err
	}
	for _, raw := range env.Datasets {
		if _, err := store.Import([]byte(raw)); err != nil {
			return backup.Envelope{}, err
		}
	}
	return env, nil
}

// isNewerBackupErr reports whether err came from a backup envelope or household
// written by a newer version of CashFlux.
func isNewerBackupErr(err error) bool {
	return errors.Is(err, backup.ErrNewer) || errors.Is(err, store.ErrNewer)
}
