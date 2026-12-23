// SPDX-License-Identifier: MIT

package documents

import (
	"context"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernelread/aidesk"
)

// spentOn is what the record of AI costs calls reading files.
const spentOn = "import"

type service struct {
	k      *kernel.Kernel
	desk   *aidesk.Desk
	agreed *agreements
	smart  *questions
}

// New returns the documents area on k. Without a service, an Offer says that there is no key.
func New(k *kernel.Kernel) API { return NewWithDesk(k, aidesk.New(k, nil)) }

// NewWithDesk returns the documents area on k, with a way to an AI service for files that cannot be read on
// the device.
func NewWithDesk(k *kernel.Kernel, desk *aidesk.Desk) API { return newService(k, desk) }

func newService(k *kernel.Kernel, desk *aidesk.Desk) service {
	return service{k: k, desk: desk, agreed: &agreements{open: map[Agreed]agreement{}}, smart: &questions{asked: map[string]bool{}}}
}

func (s service) do(ctx context.Context, name string, plan func(*kernel.Tx) error) (kernel.Receipt, error) {
	return s.k.Do(ctx, kernel.Command{Name: name, Needs: kernel.EditRecords, Plan: plan})
}
