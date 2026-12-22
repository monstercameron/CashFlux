// SPDX-License-Identifier: MIT

// Package rules is the page that keeps the rules that file transactions.
package rules

import (
	"github.com/monstercameron/GoWebFrameWerks/router"

	"github.com/monstercameron/CashFlux/internal/kernel/rules"
)

// Page returns the page. A nil page has not been rebuilt yet.
func Page(_ rules.API) router.PageFunc { return nil }
