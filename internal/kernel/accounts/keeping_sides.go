// SPDX-License-Identifier: MIT

package accounts

import (
	"slices"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
)

// Turned reports whether amounts recorded on an account would mean something else on next: in another currency, owed
// instead of owned, or taxed in another way.
func Turned(prior, next domain.Account) bool {
	currency, sign, tax := turns(prior, next)
	return currency || sign || tax
}

// HoldsForm reports whether what a household has recorded on an account does not let it become next. It is the rule of
// Edit, for a sync that puts an account that was turned on one device next to what another device recorded on it.
func HoldsForm(tx *kernel.Tx, account, next domain.Account) (bool, error) {
	if !Turned(account, next) {
		return false, nil
	}
	recorded, err := holders(tx, tx.Today())
	return len(fixed(account, next, recorded)) > 0, err
}

// KeepForm gives an account back the currency, the kind and the amounts that it had as was. What only describes it, such
// as its name and its owners, stays as it is. history are the points of its balance history that belong to was.
func KeepForm(tx *kernel.Tx, was domain.Account, history []domain.BalanceSnapshot) error {
	now, err := kernel.Require(tx, kernel.Accounts, was.ID)
	if err != nil {
		return err
	}
	if err := kernel.Put(tx, kernel.Accounts, described(was, now)); err != nil {
		return err
	}
	points, err := kernel.List(tx, kernel.BalanceSnapshots)
	if err != nil {
		return err
	}
	for _, point := range points {
		if point.AccountID != was.ID || slices.ContainsFunc(history, func(p domain.BalanceSnapshot) bool { return p.ID == point.ID }) {
			continue
		}
		if _, err := kernel.Delete(tx, kernel.BalanceSnapshots, point.ID); err != nil { // of the form that it no longer has
			return err
		}
	}
	for _, point := range history {
		if point.AccountID != was.ID {
			continue
		}
		if err := kernel.Put(tx, kernel.BalanceSnapshots, point); err != nil {
			return err
		}
	}
	return nil
}

// described returns account with everything of from that says nothing about its amounts.
func described(account, from domain.Account) domain.Account {
	account.Name, account.VarName, account.Notes, account.Custom = from.Name, from.VarName, from.Notes, from.Custom
	account.OwnerID, account.OwnershipShares, account.Scope = from.OwnerID, from.OwnershipShares, from.Scope
	account.Institution, account.InstitutionID, account.Mask, account.Lender = from.Institution, from.InstitutionID, from.Mask, from.Lender
	account.DocRefs, account.BeneficiaryNote = from.DocRefs, from.BeneficiaryNote
	account.Archived, account.ExcludeFromNetWorth = from.Archived, from.ExcludeFromNetWorth
	account.FreshnessExempt, account.FreshnessSnoozeUntil, account.RevalueDays = from.FreshnessExempt, from.FreshnessSnoozeUntil, from.RevalueDays
	return account
}
