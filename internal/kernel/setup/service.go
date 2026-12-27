// SPDX-License-Identifier: MIT

package setup

import (
	"context"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/settings"
)

type service struct {
	k      *kernel.Kernel
	sample Sample
}

var _ API = service{}

// Sample stages every record of the sample household, as it is on the day of tx, and returns the
// settings that belong to it. The records live with the storage, which this area does not know.
type Sample func(tx *kernel.Tx) (settings.Settings, error)

// New returns the setup area on k. sample is the household to look around in.
func New(k *kernel.Kernel, sample Sample) API { return service{k, sample} }

func (s service) IsSample(ctx context.Context) (bool, error) {
	return kernel.Query(ctx, s.k, func(r kernel.Reader) (bool, error) {
		active, _, err := kernel.Value(r, kernel.Values, keySample)
		return active == set, err
	})
}

func (s service) Page(ctx context.Context, view View) (Page, error) {
	return kernel.Query(ctx, s.k, func(r kernel.Reader) (Page, error) {
		return page(r, view, s.k.Today(), s.k.Allows(kernel.EditRecords), s.k.Allows(kernel.ManageMembers))
	})
}
