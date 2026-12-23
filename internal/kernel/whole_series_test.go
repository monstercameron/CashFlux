// SPDX-License-Identifier: MIT

package kernel_test

import (
	"context"
	"errors"
	"testing"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
)

func TestAWholeHouseholdIsNoPartOfASeries(t *testing.T) {
	f := kerneltest.New(t)
	_, err := f.Together(t.Context(), kernel.Command{Name: "test.series", Needs: kernel.EditRecords}, func(ctx context.Context, _ *kernel.Tx) error {
		cmd := put("test.whole", category("food", "Food"))
		cmd.Whole = true
		_, err := f.Do(ctx, cmd)
		return err
	})
	if !errors.Is(err, kernel.ErrInternal) || len(f.Store.Dump()) != 0 {
		t.Errorf("err = %v, left %v", err, f.Store.Dump())
	}
}
