// SPDX-License-Identifier: MIT

package recurring

import (
	"context"

	"github.com/monstercameron/CashFlux/internal/kernel"
)

type service struct{ k *kernel.Kernel }

var _ API = service{}

// New returns the recurring area on k.
func New(k *kernel.Kernel) API { return service{k} }

func (s service) do(ctx context.Context, name string, plan func(*kernel.Tx) error) (kernel.Receipt, error) {
	return s.k.Do(ctx, kernel.Command{Name: "recurring." + name, Needs: kernel.EditRecords, Plan: plan})
}

// problem is an error about a single field.
func problem(field, code string, args ...any) error {
	var problems kernel.Problems
	problems.Add(field, code, args...)
	return problems.Err()
}
