// SPDX-License-Identifier: MIT

// Package settings is the page that holds the settings.
package settings

import (
	"github.com/monstercameron/GoWebFrameWerks/router"

	"github.com/monstercameron/CashFlux/internal/kernel/settings"
)

// Page returns the page. A nil page has not been rebuilt yet.
func Page(_ settings.API) router.PageFunc { return nil }
