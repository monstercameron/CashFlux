// SPDX-License-Identifier: MIT

// Package categories is the page that keeps the categories.
package categories

import (
	"github.com/monstercameron/GoWebFrameWerks/router"

	"github.com/monstercameron/CashFlux/internal/kernel/categories"
)

// Page returns the page. A nil page has not been rebuilt yet.
func Page(_ categories.API) router.PageFunc { return nil }
