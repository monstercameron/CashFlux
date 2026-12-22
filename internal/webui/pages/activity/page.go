// SPDX-License-Identifier: MIT

// Package activity is the page that says who changed what.
package activity

import (
	"github.com/monstercameron/GoWebFrameWerks/router"

	"github.com/monstercameron/CashFlux/internal/kernel/activity"
)

// Page returns the page. A nil page has not been rebuilt yet.
func Page(_ activity.API) router.PageFunc { return nil }
