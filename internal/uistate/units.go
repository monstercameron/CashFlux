// SPDX-License-Identifier: MIT

package uistate

import "github.com/monstercameron/CashFlux/internal/currency"

// Units returns what the open household counts its amounts in, for what a screen shows and for what
// somebody types there. A calculation takes those of the household it works on (settings.TwoDecimals).
func Units() currency.Units { return currency.Shown() }
