// SPDX-License-Identifier: MIT

// Package artifacts is the page that keeps files.
package artifacts

import (
	"github.com/monstercameron/GoWebFrameWerks/router"

	"github.com/monstercameron/CashFlux/internal/kernel/artifacts"
)

// Page returns the page. A nil page has not been rebuilt yet.
func Page(_ artifacts.API) router.PageFunc { return nil }
