// SPDX-License-Identifier: MIT

package help_test

import (
	"slices"
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel/help"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
)

func TestViewerAndEmptyFind(t *testing.T) {
	f := kerneltest.New(t)
	f.Identity.Become(domain.RoleViewer)
	api := help.New(f.Kernel)
	ctx := t.Context()

	p, err := api.Page(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(p.Steps) != 0 || p.Next != "" || p.Taken != 0 || p.Hidden || p.AllArchived {
		t.Errorf("viewer empty page: %+v", p)
	}
	empty, err := api.Find(ctx, "backup", nil)
	if err != nil || len(empty.IDs) != 0 || empty.Instead != "" {
		t.Errorf("empty entries find: %+v, %v", empty, err)
	}
	got, err := api.Find(ctx, "backup", []help.Entry{{ID: "b", Question: "How do I make a backup?"}})
	if err != nil || !slices.Equal(got.IDs, []string{"b"}) || got.Instead != "" {
		t.Errorf("viewer find: %+v, %v", got, err)
	}
}
