// SPDX-License-Identifier: MIT

package duplicates

import "github.com/monstercameron/CashFlux/internal/kernel"

type service struct{ k *kernel.Kernel }

var _ API = service{}

// New returns the duplicates area on k.
func New(k *kernel.Kernel) API { return service{k} }
