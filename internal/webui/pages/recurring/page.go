// SPDX-License-Identifier: MIT

// Package recurring is the page that says which bills and paydays come next.
package recurring

import (
	"github.com/monstercameron/GoWebFrameWerks/router"

	"github.com/monstercameron/CashFlux/internal/kernel/recurring"
)

// Page returns the page. A nil page has not been rebuilt yet.
func Page(_ recurring.API) router.PageFunc { return nil }
