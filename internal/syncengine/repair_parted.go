// SPDX-License-Identifier: MIT

package syncengine

import (
	"maps"

	"github.com/monstercameron/CashFlux/internal/auditlog"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/accounts"
	"github.com/monstercameron/CashFlux/internal/store"
)

// partSides gives each side an account of its own when one side changed the currency of an account and both sides
// recorded something on it since. Nobody can say which of the two is right, and one account cannot count both. The
// account keeps the currency that it has in ds, and what the other side recorded goes to an account that begins as
// theirs did. A person can then move or delete what is not right.
func partSides(ds *store.Dataset, now domain.Account, here, there store.Dataset) ([]store.RecordChange, error) {
	stays, goes := here, there
	if mine, _ := domain.AccountByID(here.Accounts, now.ID); mine.Currency != now.Currency {
		stays, goes = there, here
	}
	kept, _ := domain.AccountByID(stays.Accounts, now.ID)
	was, _ := domain.AccountByID(goes.Accounts, now.ID)
	if kept.Currency != now.Currency || was.Currency == now.Currency {
		return nil, nil
	}
	for _, side := range []struct {
		ds            store.Dataset
		account, next domain.Account
	}{{stays, kept, was}, {goes, was, kept}} {
		if holds, err := holdsForm(side.ds, side.account, side.next); err != nil || !holds {
			return nil, err
		}
	}
	ours, err := usesOf(stays, now.ID)
	if err != nil {
		return nil, err
	}
	theirs, err := usesOf(goes, now.ID)
	if err != nil {
		return nil, err
	}
	maps.DeleteFunc(theirs, func(ref kernel.RecordRef, _ bool) bool { return ours[ref] })
	repaired, changes, err := inKernel(*ds, func(tx *kernel.Tx) error {
		if err := accounts.KeepForm(tx, kept, stays.BalanceSnapshots); err != nil {
			return err
		}
		return accounts.Part(tx, was, goes.BalanceSnapshots, theirs)
	})
	if err == nil && len(changes) > 0 {
		takeOver(ds, repaired)
	}
	return changes, err
}

func holdsForm(ds store.Dataset, account, next domain.Account) (holds bool, err error) {
	_, _, err = inKernel(ds, func(tx *kernel.Tx) (err error) {
		holds, err = accounts.HoldsForm(tx, account, next)
		return err
	})
	return holds, err
}

func usesOf(ds store.Dataset, accountID string) (uses map[kernel.RecordRef]bool, err error) {
	_, _, err = inKernel(ds, func(tx *kernel.Tx) (err error) {
		uses, err = accounts.UsesOf(tx, accountID)
		return err
	})
	return uses, err
}

// PartedIn finds in the entries of the history which accounts partSides made, here or on another device.
func PartedIn(entries []auditlog.Entry) []PaidTwice {
	var out []PaidTwice
	for _, e := range entries {
		if e.Command != repairCommand {
			continue
		}
		for _, c := range e.Changes {
			if _, parted := accounts.PartedFrom(c.ID); parted && c.Table == accountTable && c.Added() {
				out = append(out, PaidTwice{Bill: c.ID, Name: c.Name, What: AccountParted})
			}
		}
	}
	return inOrder(out)
}
