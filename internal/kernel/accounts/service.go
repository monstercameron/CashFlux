// SPDX-License-Identifier: MIT

package accounts

import (
	"context"
	"slices"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
)

type service struct{ k *kernel.Kernel }

var _ API = service{}

// New returns the accounts area on k.
func New(k *kernel.Kernel) API { return service{k} }

// do runs a command that changes financial records.
func (s service) do(ctx context.Context, name string, plan func(*kernel.Tx) error) (kernel.Receipt, error) {
	return s.k.Do(ctx, kernel.Command{Name: name, Needs: kernel.EditRecords, Plan: plan})
}

func (s service) SetArchived(ctx context.Context, accountID string, archived bool) (kernel.Receipt, error) {
	name := "accounts.restore"
	if archived {
		name = "accounts.archive"
	}
	return s.do(ctx, name, func(tx *kernel.Tx) error {
		account, err := kernel.Require(tx, kernel.Accounts, accountID)
		if err != nil || account.Archived == archived {
			return err
		}
		account.Archived = archived
		return kernel.Put(tx, kernel.Accounts, account)
	})
}

func (s service) ConfirmBalances(ctx context.Context, accountIDs ...string) (kernel.Receipt, error) {
	return s.do(ctx, "accounts.confirm-balances", func(tx *kernel.Tx) error {
		for _, id := range accountIDs {
			account, err := kernel.Require(tx, kernel.Accounts, id)
			if err != nil {
				return err
			}
			account.BalanceAsOf = tx.Now()
			if err := kernel.Put(tx, kernel.Accounts, account); err != nil {
				return err
			}
		}
		return nil
	})
}

func (s service) SetHouseholdDefault(ctx context.Context, accountID string) (kernel.Receipt, error) {
	return s.do(ctx, "accounts.set-household-default", func(tx *kernel.Tx) error {
		if err := requireDefault(tx, accountID); err != nil {
			return err
		}
		settings, err := kernel.Settings(tx)
		if err != nil || settings.DefaultAccountID == accountID {
			return err
		}
		settings.DefaultAccountID = accountID
		return kernel.PutSettings(tx, settings)
	})
}

func (s service) SetMemberDefault(ctx context.Context, memberID, accountID string) (MemberDefault, error) {
	var name string
	receipt, err := s.do(ctx, "accounts.set-member-default", func(tx *kernel.Tx) error {
		member, err := kernel.Require(tx, kernel.Members, memberID)
		if err != nil {
			return err
		}
		if err := requireDefault(tx, accountID); err != nil {
			return err
		}
		name = member.Name
		member.Prefs.DefaultAccountID = accountID
		return kernel.Put(tx, kernel.Members, member)
	})
	if err != nil {
		return MemberDefault{}, err
	}
	return MemberDefault{Receipt: receipt, Member: name}, nil
}

// requireDefault checks that new transactions can start on an account. No account is fine.
func requireDefault(r kernel.Reader, accountID string) error {
	if accountID == "" {
		return nil
	}
	account, err := kernel.Require(r, kernel.Accounts, accountID)
	if err != nil {
		return err
	}
	var problems kernel.Problems
	if account.Archived {
		problems.Add("account", ProblemDefaultArchived, account.Name)
	}
	return problems.Err()
}

// used reports whether a transaction is booked on an account or is the far side of a transfer
// with it.
func used(transactions []domain.Transaction, accountID string) bool {
	return slices.ContainsFunc(transactions, func(t domain.Transaction) bool {
		return t.AccountID == accountID || t.TransferAccountID == accountID
	})
}
