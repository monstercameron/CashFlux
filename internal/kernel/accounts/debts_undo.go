// SPDX-License-Identifier: MIT

package accounts

import (
	"github.com/monstercameron/CashFlux/internal/auditlog"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
)

// ProblemDebtBooked refuses to undo the conversion of a debt that has entries from after it, which have the
// one sign. Its argument is the name of the debt.
const ProblemDebtBooked = "accounts.problem.debtBooked"

// takenBack returns the debts whose last conversion was undone and not put back.
func takenBack(r kernel.Reader) (map[string]bool, error) {
	entries, err := kernel.List(r, kernel.History)
	if err != nil {
		return nil, err
	}
	undone, err := kernel.StandingOf(r)
	if err != nil {
		return nil, err
	}
	last := map[string]auditlog.Entry{}
	for _, e := range entries {
		if e.Command != repairDebt || e.IsUndo() {
			continue
		}
		for _, change := range e.Changes {
			if change.Table == kernel.Accounts.Table() && (last[change.ID].ID == "" || e.Later(last[change.ID])) {
				last[change.ID] = e
			}
		}
	}
	out := map[string]bool{}
	for account, e := range last {
		out[account], _ = undone(e.ID)
	}
	return out, nil
}

// keepConverted refuses an Undo after which a debt stores what is owed as positive again, while an entry or a
// recorded balance that came after its conversion stays with the one sign.
func keepConverted(tx *kernel.Tx) error {
	if !tx.Undoing() {
		return nil
	}
	accounts, err := kernel.Deltas(tx, kernel.Accounts)
	if err != nil {
		return err
	}
	since, err := tx.Since()
	if err != nil {
		return err
	}
	for _, d := range accounts {
		if d.Before == nil || d.After == nil || d.Before.DebtRepair == nil || d.After.DebtRepair != nil {
			continue
		}
		stays := func(accountID string, ref kernel.RecordRef, mark *domain.DebtMark) bool {
			return accountID == d.ID && mark.Of(ref.ID) && since.Changed(ref)
		}
		booked := false
		if err := kernel.Each(tx, kernel.Transactions, func(row domain.Transaction) error {
			booked = booked || stays(row.AccountID, kernel.RefOf(kernel.Transactions, row.ID), row.DebtMark)
			return nil
		}); err != nil {
			return err
		}
		if err := kernel.Each(tx, kernel.BalanceSnapshots, func(s domain.BalanceSnapshot) error {
			booked = booked || stays(s.AccountID, kernel.RefOf(kernel.BalanceSnapshots, s.ID), s.DebtMark)
			return nil
		}); err != nil {
			return err
		}
		if booked {
			return kernel.Breaks(kernel.Problem{Code: ProblemDebtBooked, Args: []any{d.After.Name}})
		}
	}
	return nil
}
