// SPDX-License-Identifier: MIT

package allocation

import "github.com/monstercameron/CashFlux/internal/kernel"

// New returns the allocation area on k, or nil while its logic has not been moved here.
func New(*kernel.Kernel) API { return nil }
