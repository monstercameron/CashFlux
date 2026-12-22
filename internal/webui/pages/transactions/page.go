// SPDX-License-Identifier: MIT

// Package transactions is the page that lists what came in and what went out.
package transactions

import (
	"github.com/monstercameron/GoWebFrameWerks/router"

	"github.com/monstercameron/CashFlux/internal/kernel/transactions"
)

// Page returns the page. A nil page has not been rebuilt yet.
func Page(_ transactions.API) router.PageFunc { return nil }
