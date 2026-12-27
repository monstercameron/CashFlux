// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package events_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/router"
	"github.com/monstercameron/GoWebFrameWerks/testkit"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/webui/design"
	page "github.com/monstercameron/CashFlux/internal/webui/pages/events"
)

func TestChoosePaymentsDirtyGuardMarksUnsavedAndBlocksEsc(t *testing.T) {
	app, api := nursery(t)
	var rt *design.Runtime
	base := page.Page(api)
	wrapped := func(ctx context.Context, rc *router.Context) h.Node {
		rt = design.Use(ctx)
		return base(ctx, rc)
	}
	s := app.Open(t, "/events", "/events?choose=room", wrapped, page.Copy)
	s.WaitFor("choose drawer", has(s, "Greengrocer"))
	s.Press("checkbox", "Greengrocer belongs to Nursery")
	if !rt.Unsaved() {
		t.Fatal("editing payment ticks did not register dirty state")
	}

	s.DispatchDocumentEventData("keydown", testkit.EventData{Key: "Escape"})
	time.Sleep(100 * time.Millisecond)
	if len(s.QueryAll(`[role="dialog"]`)) == 0 {
		t.Error("Escape closed dirty Choose payments drawer without guarding unsaved changes")
	}
}

func TestChooseBogusEventUsesFallbackTitle(t *testing.T) {
	app, api := nursery(t)
	s := open(t, app, api, "/events?choose=bogus")
	s.WaitFor("fallback title", has(s, "Choose payments"))
	s.WaitFor("empty message", has(s, "This no longer exists"))
	if strings.Contains(s.Text(), "Payments of ") {
		t.Errorf("bogus event drawer rendered dangling 'Payments of ' title: %s", s.Text())
	}
}

// The payments that are suggested are ticked already. Who only looked at them can leave without a question.
func TestLookingAtThePaymentsLeavesNothingUnsaved(t *testing.T) {
	app, api := nursery(t)
	kerneltest.Seed(t, app.Fixture, kernel.Transactions, domain.Transaction{
		ID: "lamp", AccountID: "card", Payee: "Lamp shop", Desc: "Nursery lamp", Date: app.Today().AddDate(0, 0, -1), Amount: money.New(-3000, "USD")})
	var rt *design.Runtime
	base := page.Page(api)
	s := app.Open(t, "/events", "/events?choose=room", func(ctx context.Context, rc *router.Context) h.Node {
		rt = design.Use(ctx)
		return base(ctx, rc)
	}, page.Copy)
	s.WaitFor("the payments", has(s, "Nursery costs $110 with 2 payments"))
	if rt.Unsaved() {
		t.Error("nothing was changed, and leaving asks about unsaved changes")
	}
	s.Press("checkbox", "Greengrocer belongs to Nursery")
	s.Press("checkbox", "Greengrocer belongs to Nursery")
	if rt.Unsaved() {
		t.Error("a tick that was taken back still counts as a change")
	}
	s.Press("button", "Close")
	s.WaitFor("the drawer to close", noDrawer(s))
}
