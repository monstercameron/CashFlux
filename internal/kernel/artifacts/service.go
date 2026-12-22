// SPDX-License-Identifier: MIT

package artifacts

import "github.com/monstercameron/CashFlux/internal/kernel"

// New returns the artifacts area on k, or nil while its logic has not been moved here.
func New(*kernel.Kernel) API { return nil }
