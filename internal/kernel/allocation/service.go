// SPDX-License-Identifier: MIT

package allocation

import "github.com/monstercameron/CashFlux/internal/kernel"

type service struct{ k *kernel.Kernel }

var _ API = service{}

// New returns the allocation area on k.
func New(k *kernel.Kernel) API { return service{k} }
