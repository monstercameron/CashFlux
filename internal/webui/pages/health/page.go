// SPDX-License-Identifier: MIT

// Package health is the page that judges how sound the finances are.
package health

import (
	"github.com/monstercameron/GoWebFrameWerks/router"

	"github.com/monstercameron/CashFlux/internal/kernel/health"
)

// Page returns the page. A nil page has not been rebuilt yet.
func Page(_ health.API) router.PageFunc { return nil }
