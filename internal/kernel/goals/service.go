// SPDX-License-Identifier: MIT

package goals

import "github.com/monstercameron/CashFlux/internal/kernel"

// New returns the goals area on k.
func New(k *kernel.Kernel) API { return service{k} }
