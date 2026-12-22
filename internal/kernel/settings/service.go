// SPDX-License-Identifier: MIT

package settings

import "github.com/monstercameron/CashFlux/internal/kernel"

// New returns the settings area on k, or nil while its logic has not been moved here.
func New(*kernel.Kernel) API { return nil }
