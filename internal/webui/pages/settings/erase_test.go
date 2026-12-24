// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package settings_test

import (
	"context"
	"sync/atomic"
	"testing"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/router"
	"github.com/monstercameron/GoWebFrameWerks/rx"
	"github.com/monstercameron/GoWebFrameWerks/web/observers"

	"github.com/monstercameron/GoWebFrameWidgets/ds"

	"github.com/monstercameron/CashFlux/internal/kernel/settings"
	page "github.com/monstercameron/CashFlux/internal/webui/pages/settings"
	"github.com/monstercameron/CashFlux/internal/webui/webuitest"
)

type leaveAPI struct {
	settings.API
	leave  string
	erased atomic.Bool
}

func (l *leaveAPI) Erase(_ context.Context, _ string) (settings.Erased, error) {
	l.erased.Store(true)
	return settings.Erased{Leave: l.leave}, nil
}

// Erasing the device hands off to the standalone erase-device.html URL (absolute URL from
// browserdisk.Leave). Passing it to the SPA router mangles the address into /http:/... and stops
// erase-device.html from running.
func TestEraseDoesNotSPANavigateToExternalErasePage(t *testing.T) {
	for _, tc := range []struct {
		name     string
		target   string
		wantPath string
	}{
		{"absolute erase URL", "http://localhost:49380/erase-device.html#start=abc123", "/settings"},
		{"relative erase URL", "/erase-device.html#start=abc123", "/settings"},
		{"in-app route", "/", "/"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			api := &leaveAPI{API: page.WholeExample(), leave: tc.target}
			var gotRC *router.Context
			window := observers.NewMocks()
			window.SetMediaQuery(ds.BelowMD, false)
			draw := page.Page(api)
			s := webuitest.New(t).Open(t, "/settings", "/settings?view=erase", func(ctx context.Context, rc *router.Context) h.Node {
				gotRC = rc
				return draw(observers.WithMocks(ctx, window), rc)
			}, page.Copy)
			s.Press("button", "Erase")
			s.Fill("Type Home to go on", "home")
			s.Press("button", "Erase this device")
			s.WaitFor("erase to run", api.erased.Load)
			if tc.wantPath == "/" {
				s.WaitFor("navigation to /", func() bool { return gotRC.Location(rx.Untracked()).Path == "/" })
			}
			if got := gotRC.Location(rx.Untracked()).Path; got != tc.wantPath {
				t.Errorf("SPA router path = %q after Erase returning %q, want %q", got, tc.target, tc.wantPath)
			}
		})
	}
}
