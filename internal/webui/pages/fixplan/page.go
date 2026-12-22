// SPDX-License-Identifier: MIT

// Package fixplan is the page that is Fix my finances, which says what to do first.
package fixplan

import (
	"github.com/monstercameron/GoWebFrameWerks/router"

	"github.com/monstercameron/CashFlux/internal/kernel/fixplan"
)

// Page returns the page. A nil page has not been rebuilt yet.
func Page(_ fixplan.API) router.PageFunc { return nil }
