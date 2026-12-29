// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package accounts_test

import (
	"context"
	"testing"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/router"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/webui/design"
	page "github.com/monstercameron/CashFlux/internal/webui/pages/accounts"
)

// A balance typed into "Update balances" and not saved was lost without a word when the drawer was closed or the app
// brought itself up to date.
func TestATypedBalanceIsNotLostWithoutAQuestion(t *testing.T) {
	app, api := household(t, old(checking()), savings(), old(sapphire()))
	build := page.Page(api)
	var here *design.Runtime
	s := app.Open(t, "/accounts", "/accounts?open=confirm", func(ctx context.Context, rc *router.Context) h.Node {
		here = design.Use(ctx)
		return build(ctx, rc)
	}, page.Copy)
	if here.Unsaved() {
		t.Fatal("nothing was typed, and there is something unsaved")
	}
	enter(s, "Rainy Day Savings", "9,420")
	s.WaitFor("the balance to count as unsaved", here.Unsaved)
	s.Press("button", "Done")
	time.Sleep(100 * time.Millisecond) // the question is one of the browser, which nobody answers here
	if closed(s)() {
		t.Error("the drawer closed without an answer to the question")
	}
}

func TestASavedBalanceIsNoLongerUnsaved(t *testing.T) {
	app, api := household(t, old(checking()), savings())
	build := page.Page(api)
	var here *design.Runtime
	s := app.Open(t, "/accounts", "/accounts?open=confirm", func(ctx context.Context, rc *router.Context) h.Node {
		here = design.Use(ctx)
		return build(ctx, rc)
	}, page.Copy)
	enter(s, "Rainy Day Savings", "9,420")
	s.Press("button", "Save Rainy Day Savings")
	s.WaitFor("the line to close", has(s, "Rainy Day Savings: now $9,420"))
	s.WaitFor("nothing to be unsaved", func() bool { return !here.Unsaved() })
	s.Press("button", "Done")
	s.WaitFor("the drawer to close", closed(s))
}

// Only the balances that wait were asked about. One under "Confirmed lately" was lost without a word.
func TestABalanceThatWasConfirmedLatelyIsNotLostWithoutAQuestion(t *testing.T) {
	recent := checking()
	recent.BalanceAsOf = day(9)
	for name, others := range map[string][]domain.Account{"alone": nil, "beside one that waits": {savings()}} {
		t.Run(name, func(t *testing.T) {
			app, api := household(t, append(others, recent)...)
			build := page.Page(api)
			var here *design.Runtime
			s := app.Open(t, "/accounts", "/accounts?open=confirm", func(ctx context.Context, rc *router.Context) h.Node {
				here = design.Use(ctx)
				return build(ctx, rc)
			}, page.Copy)
			enter(s, "Everyday Checking", "2,400")
			s.WaitFor("the balance to count as unsaved", here.Unsaved)
		})
	}
}
