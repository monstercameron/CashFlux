// SPDX-License-Identifier: MIT

package networth_test

import (
	"errors"
	"reflect"
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/networth"
)

// TestChoosePart2 checks error handling, viewer access, Undo, and empty-household behaviour for Choose.
func TestChoosePart2(t *testing.T) {
	ctx := t.Context()
	f, api := empty(t)

	before := f.Store.Dump()
	receipt, err := api.Choose(ctx, networth.Choice{Months: 24, Full: true})
	if err != nil {
		t.Fatalf("empty household Choose: %v", err)
	}
	if _, err := f.Undo(ctx, receipt); err != nil || !reflect.DeepEqual(before, f.Store.Dump()) {
		t.Fatalf("Undo Choose did not restore empty state: %v", err)
	}

	f.Identity.Become(domain.RoleViewer)
	receipt, err = api.Choose(ctx, networth.Choice{Months: 12})
	if err != nil {
		t.Fatalf("viewer Choose: %v", err)
	}
	if _, err := f.Undo(ctx, receipt); err != nil || !reflect.DeepEqual(before, f.Store.Dump()) {
		t.Fatalf("Undo viewer Choose: %v", err)
	}

	f.Identity.Become("stranger")
	if _, err := api.Choose(ctx, networth.Choice{Months: 12}); !errors.Is(err, kernel.ErrForbidden) {
		t.Errorf("stranger Choose: got %v, want ErrForbidden", err)
	}

	f.Identity.Become(domain.RoleOwner)
	if _, err := api.Choose(ctx, networth.Choice{Months: 7}); !errors.Is(err, kernel.ErrInvalid) {
		t.Errorf("invalid months: got %v, want ErrInvalid", err)
	}
	f.Store.FailCommits(errors.New("disk full"))
	if _, err := api.Choose(ctx, networth.Choice{Months: 12}); err == nil {
		t.Error("failed commit returned nil")
	}
	f.Store.FailCommits(nil)
	if !reflect.DeepEqual(before, f.Store.Dump()) {
		t.Error("refused or failed Choose changed the dataset")
	}
}
