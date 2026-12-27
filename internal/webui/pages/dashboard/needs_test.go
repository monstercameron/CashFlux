// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package dashboard_test

import (
	"context"
	"strings"
	"testing"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/router"
	"github.com/monstercameron/GoWebFrameWerks/web/observers"
	"github.com/monstercameron/GoWebFrameWidgets/ds"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	page "github.com/monstercameron/CashFlux/internal/webui/pages/dashboard"
)

// A label or the focus finds only the first element with an id. The household has two things to decide
// now, each with a button of its own, and more in the list beside the page.
func TestNoIDTwice(t *testing.T) {
	for address, text := range map[string]string{"/": "Electricity of $96 is due tomorrow.", "/?open=look": "“Buy paint” is marked as important."} {
		s := household(t).open(t, address)
		s.WaitFor("the page", has(s, text))
		seen := map[string]bool{}
		for _, el := range s.QueryAll("[id]") {
			id, _ := el.Attr("id")
			if seen[id] {
				t.Errorf("%s has two elements with the id %q", address, id)
			}
			seen[id] = true
		}
	}
}

func TestDebtMinimumLinksToTransferForm(t *testing.T) {
	app := household(t)
	kerneltest.Seed(t, app.Fixture, kernel.Accounts, domain.Account{
		ID: "family-loan", Name: "Family Loan", Type: domain.TypeLoan, Class: domain.ClassLiability,
		OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared, Currency: "USD",
		OpeningBalance: usd(-5000_00), MinPayment: usd(100_00), DueDayOfMonth: 19,
	})
	s := app.open(t, "/?open=look")
	s.WaitFor("debt minimum need", has(s, "Family Loan of $100 is due tomorrow."))
	links := s.QueryAll(`[role="dialog"] a[href="/accounts?open=transfer&to=family-loan&amount=100.00"]`)
	if len(links) != 1 {
		t.Fatalf("expected 1 transfer link for debt minimum in Look drawer, got %d", len(links))
	}
	if got := links[0].Text(); got != "Pay" {
		t.Errorf("debt minimum action label = %q, want Pay", got)
	}
}

func TestPhoneShowsNeedsFirstAndKeepsThingsToLookAtLink(t *testing.T) {
	hld := household(t)
	window := observers.NewMocks()
	window.SetMediaQuery(ds.BelowMD, true)
	build := page.Page(hld.api)
	s := hld.Open(t, "/", "/", func(ctx context.Context, rc *router.Context) h.Node {
		return build(observers.WithMocks(ctx, window), rc)
	}, page.Copy)
	s.WaitFor("urgent need and sum", has(s, "Groceries is $38 over", "How this adds up", "things to look at"))
	text := s.Text()
	needPos := strings.Index(text, "Groceries is $38 over")
	sumPos := strings.Index(text, "How this adds up")
	if needPos < 0 || sumPos < 0 || needPos > sumPos {
		t.Fatalf("on phone, urgent need (pos %d) should appear before sum/chart (pos %d)", needPos, sumPos)
	}
}
