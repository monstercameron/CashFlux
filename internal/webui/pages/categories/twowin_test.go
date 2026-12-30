// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package categories_test

import (
	"context"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/categories"
	"github.com/monstercameron/CashFlux/internal/money"
	page "github.com/monstercameron/CashFlux/internal/webui/pages/categories"
	"github.com/monstercameron/CashFlux/internal/webui/webuitest"
)

type slowPage struct {
	categories.API
	delay atomic.Bool
}

func (s *slowPage) Page(ctx context.Context, v categories.View) (categories.Page, error) {
	if s.delay.Load() {
		time.Sleep(45 * time.Millisecond)
	}
	return s.API.Page(ctx, v)
}

func TestTwoWindowsMergeUpdatesBackgroundList(t *testing.T) {
	ctx := t.Context()
	app := webuitest.New(t)
	app.Clock.Set(time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC))
	app.Store.Write(t, kernel.Accounts.Table(), "chk", domain.Account{ID: "chk", Name: "Checking", Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "USD"})
	app.Store.Write(t, kernel.Categories.Table(), "cat-dining", domain.Category{ID: "cat-dining", Name: "Dining", Kind: domain.KindExpense})
	app.Store.Write(t, kernel.Categories.Table(), "cat-groceries", domain.Category{ID: "cat-groceries", Name: "Groceries", Kind: domain.KindExpense})
	app.Store.Write(t, kernel.Transactions.Table(), "t1", domain.Transaction{ID: "t1", AccountID: "chk", CategoryID: "cat-dining", Date: time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC), Amount: money.New(-50_00, "USD")})

	real := categories.New(app.Kernel)
	area := &slowPage{API: real}
	s := app.Open(t, "/categories", "/categories?q=Dining&edit=cat-dining", page.Page(area), page.Copy)
	s.WaitFor("edit drawer", func() bool { return strings.Contains(s.Text(), "Edit Dining") })

	// Simulate slow page read (> longRead = 30ms) while Form returns ErrNotFound fast.
	area.delay.Store(true)

	// Simulate another window merging cat-dining into cat-groceries and notifying via CommandFollow.
	d, err := real.Category(ctx, "cat-dining")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := real.Merge(ctx, categories.Merge{FromID: "cat-dining", Stamp: d.Stamp, Into: categories.MergeTarget{ID: "cat-groceries"}}); err != nil {
		t.Fatal(err)
	}
	app.Tell(ctx, "device.follow")

	s.WaitFor("gone drawer", func() bool { return strings.Contains(s.Text(), "This no longer exists") })
	s.WaitFor("list updated", func() bool {
		return strings.Contains(s.Text(), "No category is called")
	})
}
