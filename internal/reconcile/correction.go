// SPDX-License-Identifier: MIT

package reconcile

import (
	"fmt"
	"strings"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
)

// Correction is the amount to book on an account so that its balance becomes what the person says
// it is. booked is the balance as the account stores it, stated is the figure in the convention a
// person reads, where a debt is negative. The formula is proved in formal/lean/CashFlux/Accounts.lean.
func Correction(booked, stated int64, c Convention) (int64, error) {
	target := stated
	if c == PositiveOwed {
		var err error
		if target, err = money.Sub(0, stated); err != nil {
			return 0, fmt.Errorf("reconcile: turn the sign of a balance: %w", err)
		}
	}
	amount, err := money.Sub(target, booked)
	if err != nil {
		return 0, fmt.Errorf("reconcile: correct a balance: %w", err)
	}
	return amount, nil
}

// AdjustmentPrefix starts the id of the entry that makes an account match a statement. It tells
// that entry apart from one somebody typed.
const AdjustmentPrefix = domain.AdjustmentPrefix

// AdjustmentID is the id of such an entry for the id a form came up with.
func AdjustmentID(id string) string {
	if strings.HasPrefix(id, AdjustmentPrefix) {
		return id
	}
	return AdjustmentPrefix + id
}
