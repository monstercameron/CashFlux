// SPDX-License-Identifier: MIT

// Package dashboard is the page that says how the money is doing today.
package dashboard

import (
	"github.com/monstercameron/GoWebFrameWerks/router"

	"github.com/monstercameron/CashFlux/internal/kernel/dashboard"
)

// Page returns the page. A nil page has not been rebuilt yet.
func Page(_ dashboard.API) router.PageFunc { return nil }
