// SPDX-License-Identifier: MIT

//go:build js && wasm

package screens

import (
	"fmt"
	"time"

	"github.com/monstercameron/CashFlux/internal/appstate"
	"github.com/monstercameron/CashFlux/internal/dashboardview"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel/dashboard"
	"github.com/monstercameron/CashFlux/internal/uistate"
	"github.com/monstercameron/CashFlux/internal/widgetengine"
	"github.com/monstercameron/CashFlux/internal/widgetregistry"
	"github.com/monstercameron/CashFlux/internal/widgetrender"
)

var dashboardFrameContexts = dashboardview.NewFrameContexts(2)
var dashboardLayouts = &dashboardview.LayoutCache{}

// A one-minute clock bucket matches the existing engine-variable freshness
// bound. Date/period/FX/data/config changes invalidate independently of time.
func prepareDashboardFrames(ctx widgetrender.RenderCtx, scope string, now time.Time) *dashboardview.PreparedFrames {
	identity := dashboardview.FrameIdentity{Instance: ctx.App.InstanceID(), Revision: ctx.App.Rev(), Preferences: uistate.CurrentDataRevision(),
		Scope: scope, Base: ctx.Base, Rates: fmt.Sprintf("%#v", ctx.Rates), Start: ctx.Start, End: ctx.End, ClockMinute: now.Unix() / 60, VariablesAt: engineVarsMemo.at}
	return dashboardFrameContexts.Prepare(identity, func() widgetengine.DataCtx { return frameDataCtxAt(ctx, now) })
}

func prepareDashboardLayout(app *appstate.App, ready bool, arrangement dashboard.Arrangement) *dashboardview.PreparedLayout {
	defaults := make(map[string]domain.WidgetSpec, len(arrangement.Tiles)+1)
	if spec, ok := widgetregistry.DefaultSpec("hero"); ok {
		defaults["hero"] = spec
	}
	if ready {
		for _, tile := range arrangement.Tiles {
			if spec, ok := widgetregistry.DefaultSpec(tile.ID); ok {
				defaults[tile.ID] = spec
			}
		}
	}
	layout, _ := dashboardLayouts.Prepare(dashboardview.LayoutInput{
		Instance: app.InstanceID(), Ready: ready, Items: arrangement.Tiles, Configs: arrangement.Settings,
		Hidden: arrangement.Hidden, Specs: arrangement.Specs, Defaults: defaults,
	})
	return layout
}
