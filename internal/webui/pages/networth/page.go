// SPDX-License-Identifier: MIT

// Package networth is the page that says what the household is worth and why that changed.
package networth

import (
	"github.com/monstercameron/GoWebFrameWerks/router"

	"github.com/monstercameron/CashFlux/internal/kernel/networth"
)

// Page returns the page. A nil page has not been rebuilt yet.
func Page(_ networth.API) router.PageFunc { return nil }
