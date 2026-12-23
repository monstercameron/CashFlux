// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package dashboard_test

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWidgets/kit"

	"github.com/monstercameron/CashFlux/internal/dashlayout"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/dashboard"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/kernel/transactions"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/webui/design"
	page "github.com/monstercameron/CashFlux/internal/webui/pages/dashboard"
	"github.com/monstercameron/CashFlux/internal/webui/webuitest"
)

// fromStudio draws a tile that says whose figures it was asked for.
func fromStudio(_ context.Context, memberID, tileID string) design.Tile {
	return design.Tile{Title: kit.Lit(tileID), Body: func(context.Context) h.Node { return h.P(h.T("drawn " + tileID + " for [" + memberID + "]")) }}
}

// openOwn opens Home with everything that the household's own tiles need.
func (h home) openOwn(t *testing.T, address string) *webuitest.Screen {
	t.Helper()
	return h.Open(t, "/", address, page.New(h.api, page.Commands{Views: transactions.New(h.Kernel), CustomTile: fromStudio}), page.Copy)
}

func must(t *testing.T) func(kernel.Receipt, error) {
	return func(_ kernel.Receipt, err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
}

// withPin has the view "Food this month" on Home. It was pinned under a name it no longer has.
func withPin(t *testing.T) home {
	t.Helper()
	h := household(t)
	must(t)(transactions.New(h.Kernel).SaveView(t.Context(), "food", "Food this month", transactions.View{CategoryIDs: []string{"food"}}))
	must(t)(h.api.PinView(t.Context(), "us:pin", "food", "Eating"))
	return h
}

// withFigure has a figure from Studio on Home.
func withFigure(t *testing.T) home {
	t.Helper()
	h := household(t)
	spec := domain.WidgetSpec{SchemaVersion: domain.WidgetSpecVersion, ID: "us:worth", Kind: domain.KindKPI, Title: "What we have", Scalar: &domain.ScalarBind{Expr: "net_worth"}}
	must(t)(h.api.AddTile(t.Context(), dashboard.NewTile{ID: "us:worth", Spec: &spec, Width: dashboard.Half, Height: 1}))
	return h
}

// board returns the tiles that show on Home, in their order.
func (h home) board(t *testing.T) []string {
	t.Helper()
	a, err := h.api.Arrangement(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, tile := range a.Tiles {
		if !a.Hidden.IsHidden(tile.ID) {
			out = append(out, tile.ID)
		}
	}
	return out
}

func last(ids []string) string { return ids[len(ids)-1] }

func TestAPinnedView(t *testing.T) {
	s := withPin(t).openOwn(t, "/")
	s.WaitFor("what it comes to", has(s, "You spent $438 in 1 transaction."))
	s.WaitFor("the name it has now", has(s, "Food this month"))
	s.WaitFor("its days", has(s, "March so far"))
	if strings.Contains(s.Text(), "Eating") {
		t.Error("the name it was pinned under is still there")
	}
	leads(t, s, "These transactions", "/transactions?saved=food")
}

// The chosen member counts in both kinds of tile, and goes along to Transactions.
func TestOwnTilesOfOneMember(t *testing.T) {
	h := withPin(t)
	must(t)(h.api.AddTile(t.Context(), dashboard.NewTile{ID: "us:worth", Width: dashboard.Half, Height: 1, Spec: &domain.WidgetSpec{
		SchemaVersion: domain.WidgetSpecVersion, ID: "us:worth", Kind: domain.KindKPI, Title: "What we have", Scalar: &domain.ScalarBind{Expr: "net_worth"}}}))
	kerneltest.Seed(t, h.Fixture, kernel.Transactions,
		domain.Transaction{ID: "lunch", AccountID: "checking", Date: on(3, 16), Payee: "Noodle bar", Amount: usd(-1200), CategoryID: "food", MemberID: "ben"})
	s := h.openOwn(t, "/")
	s.WaitFor("everybody", has(s, "You spent $450 in 2 transactions."))
	s.WaitFor("Studio for everybody", has(s, "drawn us:worth for []"))
	answers, err := transactions.New(h.Kernel).SavedAnswers(t.Context(), []string{"food"}, "ben")
	if err != nil || answers["food"].Answer.Count == 2 {
		t.Fatalf("Ben has the same transactions as everybody: %+v, %v", answers, err)
	}
	s = h.openOwn(t, "/?member=ben")
	s.WaitFor("Ben alone", has(s, "You spent $12 in 1 transaction."))
	s.WaitFor("Studio for Ben", has(s, "drawn us:worth for [ben]"))
	leads(t, s, "These transactions", "/transactions?saved=food&member=ben")
}

// Taking a tile off keeps it on offer, and every step can be undone.
func TestArrangingOwnTiles(t *testing.T) {
	h := withPin(t)
	s := h.openOwn(t, "/?open=tiles")
	s.WaitFor("the list", has(s, "On this page"))
	if got := last(h.board(t)); got != "us:pin" {
		t.Fatalf("the last tile is %s", got)
	}
	s.Press("button", "Move Food this month up")
	s.WaitFor("the new place", func() bool { return last(h.board(t)) != "us:pin" })
	s.Press("button", "Undo")
	s.WaitFor("the old place", func() bool { return last(h.board(t)) == "us:pin" })

	s.Press("button", "More for Food this month")
	s.Press("menuitemradio", "Small")
	s.WaitFor("the width", func() bool {
		a, err := h.api.Arrangement(t.Context())
		return err == nil && a.Tiles[a.Place("us:pin")].ColSpan == dashboard.Small
	})

	s.Press("button", "More for Food this month")
	s.Press("menuitem", "Take off")
	s.WaitFor("the tile to go", lacks(s, "You spent $438 in 1 transaction."))
	s.Press("button", "Undo")
	s.WaitFor("the tile to return", has(s, "You spent $438 in 1 transaction."))
	s.Press("button", "More for Food this month")
	s.Press("menuitem", "Take off")
	s.Press("button", "Add Food this month")
	s.WaitFor("the tile from the list", has(s, "You spent $438 in 1 transaction."))

	s.Press("button", "More for Food this month")
	s.Press("menuitem", "Delete tile")
	s.WaitFor("the message", has(s, "Tile deleted"))
	s.WaitFor("no tile and no offer", lacks(s, "Food this month"))
	s.Press("button", "Undo")
	s.WaitFor("the deleted tile to return", has(s, "You spent $438 in 1 transaction."))
}

func TestAPinnedViewThatIsGone(t *testing.T) {
	h := withPin(t)
	must(t)(h.api.PinView(t.Context(), "us:lost", "lost", "Trips"))
	s := h.openOwn(t, "/")
	s.WaitFor("the reason", has(s, "This saved view was deleted in Transactions."))
	s.WaitFor("the other view", has(s, "You spent $438 in 1 transaction."))
	s.Press("button", "Delete tile")
	s.WaitFor("the tile to go", lacks(s, "Trips"))
	s.Press("button", "Undo")
	s.WaitFor("the tile to return", has(s, "This saved view was deleted in Transactions."))
}

// Who may only look arranges Home, and deletes nothing.
func TestAViewerAndOwnTiles(t *testing.T) {
	h := withPin(t)
	must(t)(h.api.PinView(t.Context(), "us:lost", "lost", "Trips"))
	h.Fixture.Identity.Become(domain.RoleViewer)
	s := h.openOwn(t, "/?open=tiles")
	s.WaitFor("the reason", has(s, "This saved view was deleted in Transactions."))
	s.Press("button", "More for Food this month")
	s.Find("menuitem", "Take off")
	if strings.Contains(s.Text(), "Delete tile") {
		t.Error("a member who may only look is offered to delete a tile")
	}
	s.Press("menuitem", "Take off")
	s.WaitFor("the tile to go", lacks(s, "You spent $438 in 1 transaction."))
}

func TestATileFromStudio(t *testing.T) {
	s := withFigure(t).openOwn(t, "/?open=tiles")
	s.WaitFor("the tile", has(s, "drawn us:worth for []"))
	s.WaitFor("its title", has(s, "What we have"))
	s.Press("button", "More for What we have")
	s.Find("menuitem", "Change in Studio")
	s.Press("menuitem", "Take off")
	s.WaitFor("the tile to go", lacks(s, "drawn us:worth"))
	s.Press("button", "Add What we have")
	s.WaitFor("the tile to return", has(s, "drawn us:worth for []"))
}

// A tile that cannot be shown keeps its place and says so. What is stored of it stays when it is taken
// off.
func TestADamagedTile(t *testing.T) {
	h := withFigure(t)
	kerneltest.Seed(t, h.Fixture, kernel.Placements, domain.Placement{SchemaVersion: domain.WidgetSpecVersion, ID: "us:bad", Surface: "dashboard",
		Layout: dashlayout.Item{ID: "us:bad", ColSpan: dashboard.Half, RowSpan: 1},
		Spec:   domain.WidgetSpec{SchemaVersion: domain.WidgetSpecVersion, ID: "us:bad", Kind: domain.KindBuilder, Title: "What we owe", Graph: json.RawMessage(`"no card"`)}})
	stored := len(kerneltest.All(t, h.Fixture, kernel.Placements))
	s := h.openOwn(t, "/")
	s.WaitFor("the reason", has(s, "CashFlux cannot show this tile."))
	s.WaitFor("its name", has(s, "What we owe"))
	s.WaitFor("the sound tile", has(s, "drawn us:worth for []"))
	s.Press("button", "Take off")
	s.WaitFor("the tile to go", lacks(s, "What we owe"))
	if now := len(kerneltest.All(t, h.Fixture, kernel.Placements)); now != stored {
		t.Errorf("%d tiles are stored, not %d", now, stored)
	}
	s.Press("button", "Undo")
	s.WaitFor("the tile to return", has(s, "CashFlux cannot show this tile."))
}

// unread is a dashboard on which nothing made in Studio can be read.
type unread struct {
	dashboard.API
	fails atomic.Bool
}

func (u *unread) Page(ctx context.Context, view dashboard.View) (dashboard.Page, error) {
	out, err := u.API.Page(ctx, view)
	if u.fails.Load() {
		out.Own, out.OwnFailed = nil, errors.New("no tiles")
	}
	return out, err
}

func TestStudioCannotBeRead(t *testing.T) {
	h := withFigure(t)
	api := &unread{API: h.api}
	api.fails.Store(true)
	s := h.Open(t, "/", "/", page.New(api, page.Commands{CustomTile: fromStudio}), page.Copy)
	s.WaitFor("the tile to say so", has(s, "This tile could not be worked out"))
	s.WaitFor("its title", has(s, "What we have"))
	s.WaitFor("the rest of Home", has(s, "Net worth"))
	api.fails.Store(false)
	s.Press("button", "Try again")
	s.WaitFor("the tile", has(s, "drawn us:worth for []"))
}

// noViews cannot say what saved views come to.
type noViews struct{ fails atomic.Bool }

func (v *noViews) SavedAnswers(context.Context, []string, string) (map[string]transactions.SavedAnswer, error) {
	if v.fails.Load() {
		return nil, errors.New("no views")
	}
	return map[string]transactions.SavedAnswer{"food": {SavedView: transactions.SavedView{ID: "food", Name: "Food"}, Answer: transactions.Answer{Case: transactions.NothingListed}}}, nil
}

func TestSavedViewsCannotBeRead(t *testing.T) {
	h, views := withPin(t), &noViews{}
	views.fails.Store(true)
	s := h.Open(t, "/", "/", page.New(h.api, page.Commands{Views: views}), page.Copy)
	s.WaitFor("the tile to say so", has(s, "This could not be loaded"))
	s.WaitFor("the title it was pinned under", has(s, "Eating"))
	s.WaitFor("the rest of Home", has(s, "Net worth"))
	views.fails.Store(false)
	s.Press("button", "Try again")
	s.WaitFor("the answer", has(s, "No transactions match right now."))
}

// An amount without an exchange rate is no zero: of a view of one budget nothing is left to add up.
func TestAPinnedViewWithoutARate(t *testing.T) {
	h := household(t)
	f := h.Fixture
	kerneltest.Seed(t, f, kernel.Accounts, domain.Account{ID: "swiss", Name: "Swiss savings", Class: domain.ClassAsset,
		Type: domain.TypeSavings, Currency: "CHF", OpeningBalance: money.New(50000, "CHF"), BalanceAsOf: on(3, 1)})
	kerneltest.Seed(t, f, kernel.Categories, domain.Category{ID: "ski", Name: "Skiing", Kind: domain.KindExpense})
	kerneltest.Seed(t, f, kernel.Budgets, domain.Budget{ID: "ski", Name: "Skiing", CategoryID: "ski", Period: domain.PeriodMonthly, Limit: usd(9000)})
	kerneltest.Seed(t, f, kernel.Transactions, domain.Transaction{ID: "pass", AccountID: "swiss", Date: on(3, 16), Payee: "Lift", Amount: money.New(-7000, "CHF"), CategoryID: "ski"})
	views := transactions.New(h.Kernel)
	must(t)(views.SaveView(t.Context(), "ski", "On the slopes", transactions.View{BudgetID: "ski"}))
	must(t)(views.SaveView(t.Context(), "lift", "Lift passes", transactions.View{Search: "Lift"}))
	must(t)(h.api.PinView(t.Context(), "us:ski", "ski", "On the slopes"))
	must(t)(h.api.PinView(t.Context(), "us:lift", "lift", "Lift passes"))
	s := h.openOwn(t, "/")
	s.WaitFor("both without an amount", func() bool { return strings.Count(s.Text(), "1 transaction matches.") == 2 })
	s.WaitFor("why", func() bool {
		return strings.Count(s.Text(), "That leaves out amounts in CHF, which have no exchange rate.") >= 2
	})
	for _, zero := range []string{"You spent $0", "$0 came in"} {
		if strings.Contains(s.Text(), zero) {
			t.Errorf("Home says %q of amounts nobody knows", zero)
		}
	}
}
