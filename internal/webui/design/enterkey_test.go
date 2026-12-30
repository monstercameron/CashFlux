// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package design

import (
	"context"
	"testing"

	"github.com/monstercameron/GoWebFrameWerks/app"
	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/router"
	"github.com/monstercameron/GoWebFrameWerks/rx"
	"github.com/monstercameron/GoWebFrameWerks/testkit"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
)

// Whoever held Enter for a second on "Update balances" had confirmed every balance without having seen one: the key
// opened the form, and each of its repeats sent off the next line.
func TestAHeldEnterPressesOnce(t *testing.T) {
	mounted := rx.New(false) // the server never draws what listens to the keys
	mux := router.New()
	mux.Handle("/t", func(ctx context.Context, _ *router.Context) h.Node {
		return h.Div(h.If(mounted.Get, func(ctx context.Context) h.Node {
			return Page(ctx, PageOpts{Title: kit.Lit("Accounts"), Body: func(context.Context) h.Node { return h.P() }})
		}))
	})
	ui := app.New(mux, app.WithSetup(func(ctx context.Context) context.Context { return Provide(ctx, &Runtime{Commits: rx.New(uint64(0))}) }))
	dom := testkit.New(t, testkit.WithApp(ui)).HydrateSSR("/t")
	mounted.Set(true)
	dom.Flush()
	for name, c := range map[string]struct {
		pressed testkit.EventData
		stops   bool
	}{
		"pressed": {testkit.EventData{Key: "Enter"}, false}, "held": {testkit.EventData{Key: "Enter", Repeat: true}, true},
		"an arrow held": {testkit.EventData{Key: "ArrowDown", Repeat: true}, false}, "a letter held": {testkit.EventData{Key: "a", Repeat: true}, false},
	} {
		if got := dom.DispatchDocumentEventData("keydown", c.pressed); got != c.stops {
			t.Errorf("%s: kept from the browser %t", name, got)
		}
	}
}
