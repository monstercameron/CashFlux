// SPDX-License-Identifier: MIT

// Package assistant is the page that answers questions about the money.
package assistant

import (
	"github.com/monstercameron/GoWebFrameWerks/router"

	"github.com/monstercameron/CashFlux/internal/kernel/assistant"
)

// Page returns the page. A nil page has not been rebuilt yet.
func Page(_ assistant.API) router.PageFunc { return nil }
