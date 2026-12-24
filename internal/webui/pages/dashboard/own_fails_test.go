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

	"github.com/monstercameron/CashFlux/internal/dashlayout"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/dashboard"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/kernel/transactions"
	"github.com/monstercameron/CashFlux/internal/money"
	page "github.com/monstercameron/CashFlux/internal/webui/pages/dashboard"
	"github.com/monstercameron/CashFlux/internal/widgetcfg"
)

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

// A figure of the old dashboard with a formula of its own becomes a tile with the first visit.
func TestAnOldFigureWithItsOwnFormula(t *testing.T) {
	h := household(t)
	h.Visit = func(ctx context.Context, do func(context.Context) (kernel.Receipt, error)) (kernel.Receipt, error) {
		return do(ctx)
	}
	must(t)(dashboard.NewOld(h.Kernel).Configure(t.Context(), "kpi-assets", widgetcfg.Config{"formula": "assets - 500"}))
	s := h.openOwn(t, "/")
	s.WaitFor("the tile", has(s, "drawn us:kpi-assets for []"))
	s.WaitFor("its title", has(s, "assets - 500"))
	s.WaitFor("no complaint", lacks(s, "CashFlux cannot show this tile."))
}

// notVisited is a dashboard on which a visit cannot be recorded.
type notVisited struct {
	dashboard.API
	fails atomic.Bool
}

func (v *notVisited) Visit(ctx context.Context) (kernel.Receipt, error) {
	if v.fails.Load() {
		return kernel.Receipt{}, errors.New("no visit")
	}
	return v.API.Visit(ctx)
}

// Until such a figure is stored, Studio is not asked for it, and the tile does not wait for ever.
func TestAnOldFigureThatCannotBeStored(t *testing.T) {
	h := household(t)
	h.Visit = func(ctx context.Context, do func(context.Context) (kernel.Receipt, error)) (kernel.Receipt, error) {
		return do(ctx)
	}
	must(t)(dashboard.NewOld(h.Kernel).Configure(t.Context(), "kpi-assets", widgetcfg.Config{"formula": "assets - 500"}))
	api := &notVisited{API: h.api}
	api.fails.Store(true)
	s := h.Open(t, "/", "/", page.New(api, page.Commands{CustomTile: fromStudio}), page.Copy)
	s.WaitFor("the tile to say so", has(s, "This tile could not be worked out"))
	s.WaitFor("its title", has(s, "assets - 500"))
	for _, early := range []string{"drawn us:kpi-assets", "CashFlux cannot show this tile."} {
		if strings.Contains(s.Text(), early) {
			t.Errorf("Home says %q of a tile that is not stored yet", early)
		}
	}
	api.fails.Store(false)
	s.Press("button", "Try again")
	s.WaitFor("the tile", has(s, "drawn us:kpi-assets for []"))
}
