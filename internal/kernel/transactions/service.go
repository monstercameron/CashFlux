// SPDX-License-Identifier: MIT

package transactions

import (
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernelread/aidesk"
)

type service struct {
	k     *kernel.Kernel
	desk  *aidesk.Desk
	asker *asker
}

// New returns the transactions area on k. All its suggestions are found on the device.
func New(k *kernel.Kernel) API { return NewWithDesk(k, aidesk.New(k, nil)) }

// NewWithDesk is New with a way to a service that suggests categories, too.
func NewWithDesk(k *kernel.Kernel, desk *aidesk.Desk) API { return service{k, desk, &asker{}} }
