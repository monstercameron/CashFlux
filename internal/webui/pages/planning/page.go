// SPDX-License-Identifier: MIT

// Package planning is the page that shows what the coming months look like.
package planning

import (
	"github.com/monstercameron/GoWebFrameWerks/router"

	"github.com/monstercameron/CashFlux/internal/kernel/planning"
)

// Page returns the page. A nil page has not been rebuilt yet.
func Page(_ planning.API) router.PageFunc { return nil }
