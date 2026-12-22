// SPDX-License-Identifier: MIT

// Package goals is the page that says how far the goals are.
package goals

import (
	"github.com/monstercameron/GoWebFrameWerks/router"

	"github.com/monstercameron/CashFlux/internal/kernel/goals"
)

// Page returns the page. A nil page has not been rebuilt yet.
func Page(_ goals.API) router.PageFunc { return nil }
