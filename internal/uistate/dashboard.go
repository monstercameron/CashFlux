// SPDX-License-Identifier: MIT

//go:build js && wasm

package uistate

import (
	"context"
	"log/slog"
	"maps"

	"github.com/monstercameron/CashFlux/internal/appstate"
	"github.com/monstercameron/CashFlux/internal/dashlayout"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/dashboard"
	"github.com/monstercameron/CashFlux/internal/widgetcfg"
)

var dashboardRead struct {
	app, rev uint64
	screen   int
	value    dashboard.Arrangement
	ok       bool
}

// UseDashboard returns how the dashboard is laid out. The component that calls it redraws after
// every change. The value is shared, so callers must not modify it.
func UseDashboard() dashboard.Arrangement {
	_ = UseDataRevision().Get()
	return UntrackedDashboard()
}

// UntrackedDashboard is UseDashboard for event handlers, which must not call hooks.
func UntrackedDashboard() dashboard.Arrangement {
	screen := CurrentDataRevision()
	standard := dashboard.Arrangement{
		Tiles: dashlayout.DefaultLayoutItems(), Order: dashlayout.ModeCustom, Focus: dashboard.FocusEverything,
	}
	app := appstate.Default
	host, err := Kernel()
	if err != nil {
		return standard
	}
	if r := &dashboardRead; r.ok && r.app == app.InstanceID() && r.rev == app.Rev() && r.screen == screen {
		return r.value
	}
	value, err := host.OldDashboard.Arrangement(context.Background())
	if err != nil {
		slog.Error("dashboard: read the arrangement", "err", err)
		return standard
	}
	dashboardRead.app, dashboardRead.rev, dashboardRead.screen = app.InstanceID(), app.Rev(), screen
	dashboardRead.value, dashboardRead.ok = value, true
	return value
}

// SetTileOption changes one setting of a tile.
func SetTileOption(tileID, key, value string) {
	settings := maps.Clone(UntrackedDashboard().Settings[tileID])
	if settings == nil {
		settings = widgetcfg.Config{}
	}
	settings[key] = value
	ChangeDashboard(func(ctx context.Context, api dashboard.OldAPI) (kernel.Receipt, error) {
		return api.Configure(ctx, tileID, settings)
	})
}

// ChangeDashboard runs a command of the dashboard. When it is refused a notice says why and the
// result is false.
func ChangeDashboard(run func(context.Context, dashboard.OldAPI) (kernel.Receipt, error)) bool {
	host, err := Kernel()
	if err == nil {
		_, err = run(context.Background(), host.OldDashboard)
	}
	if err != nil {
		PostNotice(KernelProblem(err), true)
	}
	return err == nil
}
