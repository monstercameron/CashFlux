// SPDX-License-Identifier: MIT

package uistate

import "github.com/monstercameron/CashFlux/internal/aiprovider"

// reachable reports whether a request can get to an address. One in the home network needs no internet.
func reachable(online bool, address string) bool { return online || aiprovider.Near(address) }
