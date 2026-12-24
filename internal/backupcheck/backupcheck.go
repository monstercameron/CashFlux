// SPDX-License-Identifier: MIT

// Package backupcheck reads a whole backup before anybody is asked to replace their data with it.
package backupcheck

import (
	"errors"
	"fmt"

	"github.com/monstercameron/CashFlux/internal/backup"
	"github.com/monstercameron/CashFlux/internal/store"
)

// ErrNewer means that a newer version of CashFlux wrote the backup or a household in it. The file is
// not damaged: this version of the app has to be updated first.
var ErrNewer = errors.New("backupcheck: written by a newer version of CashFlux")

// Read returns the backup in data after reading every household in it.
func Read(data []byte) (backup.Envelope, error) {
	env, err := backup.UnmarshalEnvelope(data)
	if err != nil {
		return backup.Envelope{}, named(err)
	}
	for _, raw := range env.Datasets {
		if _, err := store.Import([]byte(raw)); err != nil {
			return backup.Envelope{}, named(err)
		}
	}
	return env, nil
}

func named(err error) error {
	if errors.Is(err, backup.ErrNewer) || errors.Is(err, store.ErrNewer) {
		return fmt.Errorf("%w: %w", ErrNewer, err)
	}
	return err
}
