// SPDX-License-Identifier: MIT

// Package custom is the page that shows a page that a person made.
package custom

import (
	"github.com/monstercameron/GoWebFrameWerks/router"

	"github.com/monstercameron/CashFlux/internal/kernel/pages"
)

// Page returns the page. A nil page has not been rebuilt yet.
func Page(_ pages.API) router.PageFunc { return nil }
