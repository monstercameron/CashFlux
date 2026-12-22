// SPDX-License-Identifier: MIT

// Package debt is the page that says when the debts are paid off. Loans and credit cards are views of it.
package debt

import (
	"github.com/monstercameron/GoWebFrameWerks/router"

	"github.com/monstercameron/CashFlux/internal/kernel/debt"
)

// Page returns the page. A nil page has not been rebuilt yet.
func Page(_ debt.API) router.PageFunc { return nil }
