// SPDX-License-Identifier: MIT

// Package help is the page that explains the app.
package help

import (
	"github.com/monstercameron/GoWebFrameWerks/router"

	"github.com/monstercameron/CashFlux/internal/kernel/help"
)

// Page returns the page. A nil page has not been rebuilt yet.
func Page(_ help.API) router.PageFunc { return nil }
