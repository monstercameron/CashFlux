// SPDX-License-Identifier: MIT

package activity

import "github.com/monstercameron/CashFlux/internal/kernel"

type service struct{ k *kernel.Kernel }

var _ API = service{}

// New returns the activity area on k.
func New(k *kernel.Kernel) API { return service{k} }
