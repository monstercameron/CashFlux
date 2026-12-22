// SPDX-License-Identifier: MIT

// Package household is the page that keeps the people of the household and what they share.
package household

import (
	"github.com/monstercameron/GoWebFrameWerks/router"

	"github.com/monstercameron/CashFlux/internal/kernel/household"
)

// Page returns the page. A nil page has not been rebuilt yet.
func Page(_ household.API) router.PageFunc { return nil }
