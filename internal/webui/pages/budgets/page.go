// SPDX-License-Identifier: MIT

// Package budgets is the page that says what is left to spend.
package budgets

import (
	"github.com/monstercameron/GoWebFrameWerks/router"

	"github.com/monstercameron/CashFlux/internal/kernel/budgets"
)

// Page returns the page. A nil page has not been rebuilt yet.
func Page(_ budgets.API) router.PageFunc { return nil }
