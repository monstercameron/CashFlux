// SPDX-License-Identifier: MIT

package allocation

import (
	"slices"

	"github.com/monstercameron/CashFlux/internal/kernel"
)

// Reactions returns the consequences this area adds to other areas' commands.
func Reactions() []kernel.Hook {
	return []kernel.Hook{
		{Name: "allocation.account-gone", Tables: []string{kernel.Accounts.Table()}, Run: accountGone},
	}
}

// Invariants returns the rules every command must leave intact.
func Invariants() []kernel.Hook { return nil }

// accountGone takes the transfers off the list that nobody can make, because one of the accounts is
// gone.
func accountGone(tx *kernel.Tx) error {
	changes, err := kernel.Deltas(tx, kernel.Accounts)
	if err != nil {
		return err
	}
	var gone []string
	for _, c := range changes {
		if c.After == nil {
			gone = append(gone, c.ID)
		}
	}
	if len(gone) == 0 {
		return nil
	}
	open, err := kernel.List(tx, kernel.Earmarks)
	if err != nil {
		return err
	}
	var never []string
	for _, e := range open {
		if slices.Contains(gone, e.FromID) || slices.Contains(gone, e.DestinationID) {
			never = append(never, e.ID)
		}
	}
	return forget(tx, never, nil)
}

func forget(tx *kernel.Tx, ids []string, err error) error {
	for _, id := range ids {
		if err == nil {
			_, err = kernel.Delete(tx, kernel.Earmarks, id)
		}
	}
	return err
}
