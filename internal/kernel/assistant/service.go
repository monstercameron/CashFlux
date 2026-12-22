// SPDX-License-Identifier: MIT

package assistant

import "github.com/monstercameron/CashFlux/internal/kernel"

// New returns the assistant area on k, or nil while its logic has not been moved here.
func New(*kernel.Kernel) API { return nil }
