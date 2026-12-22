// SPDX-License-Identifier: MIT

// Package setup is the page that helps a new household start.
package setup

import (
	"github.com/monstercameron/GoWebFrameWerks/router"

	"github.com/monstercameron/CashFlux/internal/kernel/setup"
)

// Page returns the page. A nil page has not been rebuilt yet.
func Page(_ setup.API) router.PageFunc { return nil }
