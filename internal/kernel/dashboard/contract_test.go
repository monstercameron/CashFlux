// SPDX-License-Identifier: MIT

package dashboard_test

import (
	"errors"
	"reflect"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/dashboard"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/widgetcfg"
)

func TestNewAPIEmptyAndViewerQueries(t *testing.T) {
	f, api := fresh(t)
	ctx := t.Context()

	p, err := api.Page(ctx, dashboard.View{})
	if err != nil || !p.Empty || !p.CanEdit || len(p.Members) != 0 || p.Cash != nil {
		t.Errorf("empty Page: %+v, %v", p, err)
	}
	ch, err := api.WhatChanged(ctx, dashboard.ChangesView{})
	if err != nil || !ch.Since.IsZero() || len(ch.Items) != 0 {
		t.Errorf("empty WhatChanged: %+v, %v", ch, err)
	}
	a, err := api.Arrangement(ctx)
	if err != nil || len(a.Tiles) != 12 || a.Focus != dashboard.FocusEverything {
		t.Errorf("empty Arrangement: %+v, %v", a, err)
	}
	pv, err := api.PinnedViews(ctx)
	if err != nil || len(pv) != 0 {
		t.Errorf("empty PinnedViews: %v, %v", pv, err)
	}
	if rec, err := api.DismissUnconfirmed(ctx); err != nil || rec.Changed() {
		t.Errorf("empty DismissUnconfirmed: changed=%v, err=%v", rec.Changed(), err)
	}

	f.Identity.Become(domain.RoleViewer)
	if vp, err := api.Page(ctx, dashboard.View{}); err != nil || vp.CanEdit {
		t.Errorf("viewer Page: %+v, %v", vp, err)
	}
	if _, err := api.WhatChanged(ctx, dashboard.ChangesView{}); err != nil {
		t.Errorf("viewer WhatChanged: %v", err)
	}
	if _, err := api.Arrangement(ctx); err != nil {
		t.Errorf("viewer Arrangement: %v", err)
	}
	if _, err := api.PinnedViews(ctx); err != nil {
		t.Errorf("viewer PinnedViews: %v", err)
	}
	old := dashboard.NewOld(f.Kernel)
	if op, err := old.OldPage(ctx, march()); err != nil || op.CanEdit || !op.Empty {
		t.Errorf("viewer OldPage: %+v, %v", op, err)
	}
	if och, err := old.OldWhatChanged(ctx, dashboard.ChangesView{}); err != nil || !och.Since.IsZero() {
		t.Errorf("viewer OldWhatChanged: %+v, %v", och, err)
	}
}

type boardCase struct {
	own   bool
	setup func(*testing.T) (*kerneltest.Fixture, func() (kernel.Receipt, error))
}

func boardCases() map[string]boardCase {
	return map[string]boardCase{
		"move": {own: true, setup: func(t *testing.T) (*kerneltest.Fixture, func() (kernel.Receipt, error)) {
			f, api := fresh(t)
			return f, func() (kernel.Receipt, error) { return api.Move(t.Context(), "worth", 0) }
		}},
		"resize": {own: true, setup: func(t *testing.T) (*kerneltest.Fixture, func() (kernel.Receipt, error)) {
			f, api := fresh(t)
			return f, func() (kernel.Receipt, error) { return api.Resize(t.Context(), "budgets", dashboard.Full, 1) }
		}},
		"setHidden": {own: true, setup: func(t *testing.T) (*kerneltest.Fixture, func() (kernel.Receipt, error)) {
			f, api := fresh(t)
			return f, func() (kernel.Receipt, error) { return api.SetHidden(t.Context(), []string{"recent"}, true) }
		}},
		"focus": {own: true, setup: func(t *testing.T) (*kerneltest.Fixture, func() (kernel.Receipt, error)) {
			f, api := fresh(t)
			return f, func() (kernel.Receipt, error) { return api.Focus(t.Context(), dashboard.FocusPayday) }
		}},
		"configure": {own: true, setup: func(t *testing.T) (*kerneltest.Fixture, func() (kernel.Receipt, error)) {
			f, api := fresh(t)
			return f, func() (kernel.Receipt, error) {
				return api.Configure(t.Context(), "worth", widgetcfg.Config{"months": "12"})
			}
		}},
		"addTile": {setup: func(t *testing.T) (*kerneltest.Fixture, func() (kernel.Receipt, error)) {
			f, api := fresh(t)
			return f, func() (kernel.Receipt, error) { return api.AddTile(t.Context(), composed()) }
		}},
		"removeCustomTile": {setup: func(t *testing.T) (*kerneltest.Fixture, func() (kernel.Receipt, error)) {
			f, api := fresh(t)
			done(t)(api.AddTile(t.Context(), composed()))
			return f, func() (kernel.Receipt, error) { return api.RemoveTile(t.Context(), composed().ID) }
		}},
		"removeStandardTile": {own: true, setup: func(t *testing.T) (*kerneltest.Fixture, func() (kernel.Receipt, error)) {
			f, api := fresh(t)
			return f, func() (kernel.Receipt, error) { return api.RemoveTile(t.Context(), "recent") }
		}},
		"pinView": {setup: func(t *testing.T) (*kerneltest.Fixture, func() (kernel.Receipt, error)) {
			f, api := fresh(t)
			return f, func() (kernel.Receipt, error) { return api.PinView(t.Context(), "us:pin1", "view-1", "Trips") }
		}},
		"unpinView": {setup: func(t *testing.T) (*kerneltest.Fixture, func() (kernel.Receipt, error)) {
			f, api := fresh(t)
			done(t)(api.PinView(t.Context(), "us:pin1", "view-1", "Trips"))
			return f, func() (kernel.Receipt, error) { return api.UnpinView(t.Context(), "view-1") }
		}},
		"dismissUnconfirmed": {own: true, setup: func(t *testing.T) (*kerneltest.Fixture, func() (kernel.Receipt, error)) {
			f, api := fresh(t)
			a := account("chk", "USD", 100)
			a.BalanceAsOf = time.Time{}
			kerneltest.Seed(t, f, kernel.Accounts, a)
			return f, func() (kernel.Receipt, error) { return api.DismissUnconfirmed(t.Context()) }
		}},
		"dismissSetup": {own: true, setup: func(t *testing.T) (*kerneltest.Fixture, func() (kernel.Receipt, error)) {
			f, api := fresh(t)
			return f, func() (kernel.Receipt, error) { return api.DismissSetup(t.Context()) }
		}},
		"visit": {own: true, setup: func(t *testing.T) (*kerneltest.Fixture, func() (kernel.Receipt, error)) {
			f, api := fresh(t)
			return f, func() (kernel.Receipt, error) { return api.Visit(t.Context()) }
		}},
		"caughtUp": {own: true, setup: func(t *testing.T) (*kerneltest.Fixture, func() (kernel.Receipt, error)) {
			f, api := fresh(t)
			return f, func() (kernel.Receipt, error) { return api.CaughtUp(t.Context()) }
		}},
	}
}

func TestNewAPICommandsErrorViewerAndUndo(t *testing.T) {
	for name, tc := range boardCases() {
		t.Run(name, func(t *testing.T) {
			f, run := tc.setup(t)
			ctx := t.Context()
			before := f.Store.Dump()

			f.Identity.Become(domain.RoleViewer)
			rec, err := run()
			if tc.own {
				if err != nil {
					t.Fatalf("viewer got %v", err)
				}
				done(t)(f.Undo(ctx, rec))
			} else if !errors.Is(err, kernel.ErrForbidden) {
				t.Fatalf("viewer got %v, want ErrForbidden", err)
			}
			f.Identity.Become(domain.RoleOwner)

			f.Store.FailCommits(errors.New("disk full"))
			if _, err := run(); err == nil || !reflect.DeepEqual(before, f.Store.Dump()) {
				t.Fatalf("failed commit hidden or wrote data: %v", err)
			}
			f.Store.FailCommits(nil)

			rec, err = run()
			if err != nil || !rec.Changed() {
				t.Fatalf("command failed: changed=%v, err=%v", rec.Changed(), err)
			}
			if _, err := f.Undo(ctx, rec); err != nil || !reflect.DeepEqual(before, f.Store.Dump()) {
				t.Fatalf("undo did not restore dataset: %v", err)
			}
		})
	}
}

func TestNewAPIDamagedRecordsError(t *testing.T) {
	ctx := t.Context()
	f, api := fresh(t)
	done(t)(api.Visit(ctx))
	done(t)(api.CaughtUp(ctx))
	damaged(f, "accounts damaged on purpose")
	f.Store.Write(t, kernel.Accounts.Table(), "broken", "not a record")
	if _, err := api.Page(ctx, dashboard.View{}); err == nil {
		t.Error("Page hid damaged accounts")
	}
	if _, err := api.WhatChanged(ctx, dashboard.ChangesView{}); err == nil {
		t.Error("WhatChanged hid damaged accounts")
	}

	f2, api2 := fresh(t)
	damaged(f2, "placements damaged on purpose")
	f2.Store.Write(t, kernel.Placements.Table(), "broken", "not a record")
	if _, err := api2.Arrangement(ctx); err == nil {
		t.Error("Arrangement hid damaged placements")
	}
	if _, err := api2.PinnedViews(ctx); err == nil {
		t.Error("PinnedViews hid damaged placements")
	}
}
