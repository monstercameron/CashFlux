// SPDX-License-Identifier: MIT

package categories

import "github.com/monstercameron/CashFlux/internal/kernel"

type service struct{ k *kernel.Kernel }

var _ API = service{}

// New returns the categories area on k.
func New(k *kernel.Kernel) API { return service{k} }
