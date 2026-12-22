// SPDX-License-Identifier: MIT

// Package allocate is the page that decides where spare money goes.
package allocate

import (
	"github.com/monstercameron/GoWebFrameWerks/router"

	"github.com/monstercameron/CashFlux/internal/kernel/allocation"
)

// Page returns the page. A nil page has not been rebuilt yet.
func Page(_ allocation.API) router.PageFunc { return nil }
