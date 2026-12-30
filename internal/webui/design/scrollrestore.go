// SPDX-License-Identifier: MIT

package design

import "github.com/monstercameron/CashFlux/internal/stopgap"

func trackPageScroll() { stopgap.TrackPageScroll() }

func tryRestoreScroll() { stopgap.TryRestoreScroll() }

// onReturn is a variable for tests, which have no window to go back in.
var onReturn = stopgap.OnReturn
