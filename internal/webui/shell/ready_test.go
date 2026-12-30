// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package shell_test

import (
	"context"
	"testing"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/router"

	"github.com/monstercameron/CashFlux/internal/kernel/household"
	"github.com/monstercameron/CashFlux/internal/kernel/pages"
	"github.com/monstercameron/CashFlux/internal/kernel/settings"
	"github.com/monstercameron/CashFlux/internal/webui/shell"
	"github.com/monstercameron/CashFlux/internal/webui/webuitest"
)

func TestFrameEmitsAppReadyAttribute(t *testing.T) {
	app := webuitest.New(t)
	layout := shell.Frame(shell.Areas{
		Household: household.New(app.Kernel, new(household.Memory), app.Tell),
		Pages:     pages.New(app.Kernel),
		Settings:  settings.NewWithHost(app.Kernel, device{}),
	})
	s := app.Open(t, "/{page...}", "/accounts", func(ctx context.Context, rc *router.Context) h.Node {
		return layout(ctx, rc, h.Main(h.H1(h.T("Accounts"))))
	}, shell.Copy)
	ready := s.QueryAll(`[data-app-ready="true"]`)
	if len(ready) == 0 {
		t.Fatal("mounted shell is missing data-app-ready=\"true\"")
	}
}
