// SPDX-License-Identifier: MIT

// Package admin is the page that is for the people who run a CashFlux server.
package admin

import (
	"github.com/monstercameron/GoWebFrameWerks/router"

	"github.com/monstercameron/CashFlux/internal/kernel/admin"
)

// Page returns the page. A nil page has not been rebuilt yet.
func Page(_ admin.API) router.PageFunc { return nil }
