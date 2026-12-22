// SPDX-License-Identifier: MIT

package documents

import (
	"context"

	"github.com/monstercameron/CashFlux/internal/kernel"
)

type service struct {
	k      *kernel.Kernel
	reader Reader
	agreed *agreements
}

// New returns the documents area on k. Without a service, an Offer says that there is no key.
func New(k *kernel.Kernel) API { return NewWithReader(k, nil) }

// NewWithReader returns the documents area on k, with a way to an AI service for files that cannot be
// read on the device. A nil reader is none.
func NewWithReader(k *kernel.Kernel, reader Reader) API { return newService(k, reader) }

func newService(k *kernel.Kernel, reader Reader) service {
	return service{k: k, reader: reader, agreed: &agreements{open: map[Agreed]agreement{}}}
}

func (s service) do(ctx context.Context, name string, plan func(*kernel.Tx) error) (kernel.Receipt, error) {
	return s.k.Do(ctx, kernel.Command{Name: name, Needs: kernel.EditRecords, Plan: plan})
}
