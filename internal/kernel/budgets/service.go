// SPDX-License-Identifier: MIT

package budgets

import "github.com/monstercameron/CashFlux/internal/kernel"

type service struct{ k *kernel.Kernel }

var _ API = service{}

// New returns the budgets area on k.
func New(k *kernel.Kernel) API { return service{k} }
