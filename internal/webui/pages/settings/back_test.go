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

	page "github.com/monstercameron/CashFlux/internal/webui/pages/settings"
	"github.com/monstercameron/CashFlux/internal/webui/webuitest"
)

// Whom Setup sent to the form for the main currency goes back there when it closes. No other word and no
// other form leads anywhere.
func TestBackToSetup(t *testing.T) {
	for address, want := range map[string]string{
		"/settings?view=currencies&open=base&back=setup":               "/setup",
		"/settings?view=currencies&open=base":                          "/settings",
		"/settings?view=currencies&open=base&back=accounts":            "/settings",
		"/settings?view=currencies&open=base&back=https://example.com": "/settings",
		"/settings?view=currencies&open=new&back=setup":                "/settings",
	} {
		var at atomic.Pointer[router.Context] // the latest: the first one is that of the server, which stays where it is
		s := webuitest.New(t).Open(t, "/settings", address, func(ctx context.Context, rc *router.Context) h.Node {
			at.Store(rc)
			return page.SavingPage(&fake{API: page.WholeExample()})(ctx, rc)
		}, page.Copy)
		s.Press("button", "Cancel")
		s.WaitFor("the way from "+address+" to "+want, func() bool {
			rc := at.Load()
			where := rc.Location(rx.Untracked())
			return where.Path == want && (want == "/setup" || rc.Query(rx.Untracked(), "open") == "")
		})
	}
}
