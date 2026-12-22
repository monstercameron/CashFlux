// SPDX-License-Identifier: MIT

// Package notifications is the page that lists what needs attention.
package notifications

import (
	"github.com/monstercameron/GoWebFrameWerks/router"

	"github.com/monstercameron/CashFlux/internal/kernel/notifications"
)

// Page returns the page. A nil page has not been rebuilt yet.
func Page(_ notifications.API) router.PageFunc { return nil }
