// SPDX-License-Identifier: MIT

package kernelread

import (
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/reconcile"
)

// StatementForm is the half done match of an account with a statement, as it is saved, or empty when
// there is none.
func StatementForm(r kernel.Reader, account domain.Account) (string, error) {
	raw, _, err := kernel.Value(r, kernel.Values, reconcile.DraftKey(account.ID))
	if err != nil {
		return "", err
	}
	return reconcile.Draft(raw, account.StatementSince), nil
}
