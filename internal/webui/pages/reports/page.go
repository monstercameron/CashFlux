// SPDX-License-Identifier: MIT

// Package reports is the page that says where the money went.
package reports

import (
	"github.com/monstercameron/GoWebFrameWerks/router"

	"github.com/monstercameron/CashFlux/internal/kernel/reports"
)

// Page returns the page. A nil page has not been rebuilt yet.
func Page(_ reports.API) router.PageFunc { return nil }
