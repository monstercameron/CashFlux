// SPDX-License-Identifier: MIT

package categories

import (
	"context"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernelread/aidesk"
)

type service struct {
	k      *kernel.Kernel
	desk   *aidesk.Desk
	agreed *aidesk.Agreements
}

var _ API = service{}

// New returns the categories area on k without an AI service.
func New(k *kernel.Kernel) API { return NewWithDesk(k, nil) }

// NewWithDesk returns the categories area on k, sending glyph proposals through desk.
func NewWithDesk(k *kernel.Kernel, desk *aidesk.Desk) API {
	if desk == nil {
		desk = aidesk.New(k, nil)
	}
	return service{k: k, desk: desk, agreed: &aidesk.Agreements{}}
}

// query answers from the categories and transactions as they are now.
func query[T any](ctx context.Context, s service, answer func(*books) (T, error)) (T, error) {
	return kernel.Query(ctx, s.k, func(r kernel.Reader) (T, error) {
		b, err := load(r, s.k.Today())
		if err != nil {
			var none T
			return none, err
		}
		return answer(b)
	})
}

func (s service) change(ctx context.Context, name string, plan func(*kernel.Tx, *books) error) (kernel.Receipt, error) {
	return s.k.Do(ctx, kernel.Command{Name: "categories." + name, Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
		b, err := load(tx, s.k.Today())
		if err != nil {
			return err
		}
		return plan(tx, b)
	}})
}

// refuse returns the error for one problem with what was asked.
func refuse(field, code string, args ...any) error {
	var problems kernel.Problems
	problems.Add(field, code, args...)
	return problems.Err()
}
