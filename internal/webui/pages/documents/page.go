// SPDX-License-Identifier: MIT

// Package documents is the page that brings in statements and receipts.
package documents

import (
	"github.com/monstercameron/GoWebFrameWerks/router"

	"github.com/monstercameron/CashFlux/internal/kernel/documents"
)

// Page returns the page. A nil page has not been rebuilt yet.
func Page(_ documents.API) router.PageFunc { return nil }
