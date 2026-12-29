// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package shell

import (
	"context"
	"strings"
	"testing"

	"github.com/monstercameron/GoWebFrameWerks/app"
	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/router"
	"github.com/monstercameron/GoWebFrameWerks/rx"
	"github.com/monstercameron/GoWebFrameWerks/testkit"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

func TestCloseOnMoveClosesShellOverlays(t *testing.T) {
	side := rx.New(true)
	who := &person{shown: rx.New(choosing{open: true}), open: rx.New(true)}
	news := &bell{open: rx.New(true)}
	find := &finder{now: rx.New(&lookup{open: rx.New(true)})}

	mux := router.New()
	mux.Handle("/{rest...}", func(ctx context.Context, rc *router.Context) h.Node {
		closeOnMove(ctx, rc, side, who, news, find)
		return h.Div()
	}, router.KeepAlive())

	env := testkit.New(t, testkit.WithApp(app.New(mux)), testkit.InitialURL("/accounts"))
	dom := env.MountApp()

	// Initial mount must not close overlays that opened at start (such as a locked person picker).
	if !side.Peek() || !who.open.Peek() || !news.open.Peek() || !find.isOpen() {
		t.Fatalf("initial mount closed overlays: side=%v who=%v news=%v find=%v",
			side.Peek(), who.open.Peek(), news.open.Peek(), find.isOpen())
	}

	dom.Router().Navigate("/budgets")
	env.Flush()
	if side.Peek() || who.open.Peek() || news.open.Peek() || find.isOpen() {
		t.Fatalf("navigation left overlay open: side=%v who=%v news=%v find=%v",
			side.Peek(), who.open.Peek(), news.open.Peek(), find.isOpen())
	}

	// Opening the bell and clicking a notification row (/notifications?open=1) also closes it.
	news.open.Set(true)
	dom.Router().Navigate("/budgets?open=1")
	env.Flush()
	if news.open.Peek() {
		t.Fatal("query navigation did not close bell popover")
	}
}

func TestBottomBarMarksHomeOnlyOnHome(t *testing.T) {
	mux := router.New()
	mux.Handle("/{rest...}", func(ctx context.Context, _ *router.Context) h.Node {
		return bottomBar(ctx, design.Read(ctx, func(context.Context) (chosen, error) { return chosen{}, nil }), rx.New(false))
	}, router.KeepAlive())

	ui := app.New(mux,
		app.WithI18n(i18n.Config{DefaultLocale: "en", Supported: []string{"en"}, Bundle: design.Bundle(Copy)}),
		app.WithSetup(func(ctx context.Context) context.Context {
			return design.Provide(ctx, &design.Runtime{Commits: rx.New(uint64(0))})
		}),
	)
	env := testkit.New(t, testkit.WithApp(ui), testkit.InitialURL("/"))
	dom := env.MountApp()

	homeCurrent := func() string {
		for _, a := range dom.QueryAll("a") {
			if href, _ := a.Attr("href"); href == "/" {
				v, _ := a.Attr("aria-current")
				return v
			}
		}
		return ""
	}
	if got := homeCurrent(); got != "page" {
		t.Fatalf("on /: Home aria-current=%q, want page", got)
	}

	dom.Router().Navigate("/accounts")
	env.Flush()
	if got := homeCurrent(); got != "" {
		t.Fatalf("on /accounts: Home aria-current=%q, want empty", got)
	}

	dom.Router().Navigate("/")
	env.Flush()
	if got := homeCurrent(); got != "page" {
		t.Fatalf("back on /: Home aria-current=%q, want page", got)
	}
}

func TestBottomBarHidesAddForViewer(t *testing.T) {
	f := kerneltest.New(t)
	commits := rx.New(uint64(0))
	f.Identity.Become(domain.RoleViewer)

	mux := router.New()
	mux.Handle("/{rest...}", func(ctx context.Context, _ *router.Context) h.Node {
		return bottomBar(ctx, design.Read(ctx, func(context.Context) (chosen, error) { return chosen{}, nil }), rx.New(false))
	}, router.KeepAlive())

	ui := app.New(mux,
		app.WithI18n(i18n.Config{DefaultLocale: "en", Supported: []string{"en"}, Bundle: design.Bundle(Copy)}),
		app.WithSetup(func(ctx context.Context) context.Context {
			return design.Provide(ctx, &design.Runtime{Kernel: f.Kernel, Commits: commits})
		}),
	)
	env := testkit.New(t, testkit.WithApp(ui), testkit.InitialURL("/"))
	dom := env.MountApp()

	hasAdd := func() bool {
		for _, el := range dom.QueryAll("button, a") {
			if strings.TrimSpace(el.Text()) == "Add" {
				return true
			}
		}
		return false
	}

	if hasAdd() {
		t.Error("viewer sees Add button in phone bottom bar")
	}

	f.Identity.Become(domain.RoleOwner)
	commits.Set(1)
	env.Flush()
	if !hasAdd() {
		t.Error("owner does not see Add button in phone bottom bar")
	}

	f.Identity.Become(domain.RoleViewer)
	commits.Set(2)
	env.Flush()
	if hasAdd() {
		t.Error("Add button stayed visible after switching back to viewer")
	}
}
