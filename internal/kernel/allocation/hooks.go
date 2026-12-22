// SPDX-License-Identifier: MIT

package allocation

import (
	"slices"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernelread"
	"github.com/monstercameron/CashFlux/internal/waiting"
)

// Reactions returns the consequences this area adds to other areas' commands.
func Reactions() []kernel.Hook {
	return []kernel.Hook{
		{Name: "allocation.transferred", Tables: []string{kernel.Transactions.Table()}, Run: transferred},
		{Name: "allocation.account-gone", Tables: []string{kernel.Accounts.Table()}, Run: accountGone},
	}
}

// Invariants returns the rules every command must leave intact.
func Invariants() []kernel.Hook { return nil }

// transferred takes a transfer off the list when somebody enters it.
func transferred(tx *kernel.Tx) error {
	changes, err := kernel.Deltas(tx, kernel.Transactions)
	if err != nil {
		return err
	}
	var added []domain.Transaction
	for _, c := range changes {
		if c.Before == nil && c.After != nil && c.After.TransferAccountID != "" {
			added = append(added, *c.After)
		}
	}
	if len(added) == 0 {
		return nil
	}
	open, err := kernel.List(tx, kernel.Earmarks)
	if err != nil || len(open) == 0 {
		return err
	}
	household, err := kernel.Settings(tx)
	if err != nil {
		return err
	}
	accounts, err := kernel.ByID(tx, kernel.Accounts)
	if err != nil {
		return err
	}
	made, err := waiting.Made(open, added, func(id string) (domain.Account, bool) { a, ok := accounts[id]; return a, ok }, kernelread.Rates(household))
	return forget(tx, made, err)
}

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
