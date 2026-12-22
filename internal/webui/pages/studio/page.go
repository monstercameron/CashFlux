// SPDX-License-Identifier: MIT

// Package studio is the page that is where people build their own figures and pages.
package studio

import (
	"github.com/monstercameron/GoWebFrameWerks/router"

	"github.com/monstercameron/CashFlux/internal/kernel/studio"
)

// Page returns the page. A nil page has not been rebuilt yet.
func Page(_ studio.API) router.PageFunc { return nil }
