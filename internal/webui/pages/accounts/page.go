// SPDX-License-Identifier: MIT

// Package accounts is the page that says what the household owns and owes, account by account.
package accounts

import (
	"github.com/monstercameron/GoWebFrameWerks/router"

	"github.com/monstercameron/CashFlux/internal/kernel/accounts"
)

// Page returns the page. A nil page has not been rebuilt yet.
func Page(_ accounts.API) router.PageFunc { return nil }
