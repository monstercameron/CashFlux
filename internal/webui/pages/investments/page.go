// SPDX-License-Identifier: MIT

// Package investments is the page that says how the investments are doing.
package investments

import (
	"github.com/monstercameron/GoWebFrameWerks/router"

	"github.com/monstercameron/CashFlux/internal/kernel/investments"
)

// Page returns the page. A nil page has not been rebuilt yet.
func Page(_ investments.API) router.PageFunc { return nil }
