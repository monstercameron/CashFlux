// SPDX-License-Identifier: MIT

// Package duplicates is the page that finds transactions that were entered twice.
package duplicates

import (
	"github.com/monstercameron/GoWebFrameWerks/router"

	"github.com/monstercameron/CashFlux/internal/kernel/duplicates"
)

// Page returns the page. A nil page has not been rebuilt yet.
func Page(_ duplicates.API) router.PageFunc { return nil }
