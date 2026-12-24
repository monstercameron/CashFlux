// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package webui

import (
	"context"
	"io"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/app"
	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/router"
	"github.com/monstercameron/GoWebFrameWerks/rx"
	"github.com/monstercameron/GoWebFrameWerks/testkit"

	"github.com/monstercameron/CashFlux/internal/appstate"
	"github.com/monstercameron/CashFlux/internal/device"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/apphost"
	"github.com/monstercameron/CashFlux/internal/kernel/dashboard"
	"github.com/monstercameron/CashFlux/internal/kernel/documents"
	"github.com/monstercameron/CashFlux/internal/kernel/notifications"
	"github.com/monstercameron/CashFlux/internal/kernel/transactions"
	"github.com/monstercameron/CashFlux/internal/kernelcopy"
	"github.com/monstercameron/CashFlux/internal/webui/design"
	"github.com/monstercameron/CashFlux/internal/webui/pages/accounts"
	"github.com/monstercameron/CashFlux/internal/webui/pages/settings"
	"github.com/monstercameron/CashFlux/internal/webui/shell"
	"github.com/monstercameron/CashFlux/internal/widgetcfg"
)

type spyObserver struct {
	mu       sync.Mutex
	receipts []kernel.Receipt
}

func (s *spyObserver) Committed(_ context.Context, r kernel.Receipt) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.receipts = append(s.receipts, r)
}

func (s *spyObserver) names() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]string, len(s.receipts))
	for i, r := range s.receipts {
		out[i] = r.Command
	}
	return out
}

func (s *spyObserver) reset() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.receipts = nil
}

type spyNotifications struct {
	notifications.API
	checks atomic.Int64
	visits atomic.Int64
}

func (s *spyNotifications) Check(ctx context.Context) (notifications.Raised, error) {
	s.checks.Add(1)
	return s.API.Check(ctx)
}

func (s *spyNotifications) Visit(ctx context.Context, wins ...string) (kernel.Receipt, error) {
	s.visits.Add(1)
	return s.API.Visit(ctx, wins...)
}

type spyDashboard struct {
	dashboard.API
	visits atomic.Int64
}

func (s *spyDashboard) Visit(ctx context.Context) (kernel.Receipt, error) {
	s.visits.Add(1)
	return s.API.Visit(ctx)
}

type spyTransactions struct {
	transactions.API
	asks atomic.Int64
}

func (s *spyTransactions) AskSmart(ctx context.Context) (int, error) {
	s.asks.Add(1)
	return s.API.AskSmart(ctx)
}

type spyDocuments struct {
	documents.API
	asks atomic.Int64
}

func (s *spyDocuments) AskSmart(ctx context.Context, id string) (int, error) {
	s.asks.Add(1)
	return s.API.AskSmart(ctx, id)
}

type readonlyTB struct{ testing.TB }

func (tb readonlyTB) Errorf(format string, args ...any) {
	tb.Helper()
	if len(args) == 2 && strings.HasPrefix(format, "testkit: %s %q uses a selector") {
		switch args[1] {
		case "input:invalid", `input[type="radio"]:checked:enabled`, `input[type="radio"]:enabled`:
			return
		}
	}
	tb.TB.Errorf(format, args...)
}

// TestMountingPagesWritesNothing verifies that opening any page inside the shell does not run a
// command, check for alerts, record a visit, or ask a smart service without a person acting.
func TestMountingPagesWritesNothing(t *testing.T) {
	state, err := appstate.New(io.Discard, true)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = state.Store().Close() })
	if err := apphost.AddSampleHistory(t.Context(), state); err != nil {
		t.Fatal(err)
	}
	commits := design.NewCommits()
	spy := &spyObserver{}
	observers := []kernel.Observer{commits, spy}
	host, err := apphost.New(state, apphost.Options{Observers: observers, Settings: device.New(state, device.Options{Observers: observers})})
	if err != nil {
		t.Fatal(err)
	}
	// Configure an old formula tile so dashboard.Visit would migrate it if called on mount.
	if _, err := dashboard.NewOld(host.Kernel).Configure(t.Context(), "kpi-assets", widgetcfg.Config{"formula": "assets - 500"}); err != nil {
		t.Fatal(err)
	}

	notifs := &spyNotifications{API: host.Notifications}
	dash := &spyDashboard{API: host.Dashboard}
	txns := &spyTransactions{API: host.Transactions}
	docs := &spyDocuments{API: host.Documents}
	host.Notifications, host.Dashboard, host.Transactions, host.Documents = notifs, dash, txns, docs

	own, err := host.Pages.List(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	all := pages(host, accounts.Device{}, settings.Device{}, false, false)
	catalogs := []i18n.Catalog{shell.Copy}
	for _, p := range all {
		catalogs = append(catalogs, p.copy)
	}
	bundle, translate := design.Bundle(catalogs...), translated(func(key string, _ ...any) string { return key })
	frame := shell.Frame(shell.Areas{Household: host.Household, Pages: host.Pages, Settings: host.Settings, Menu: host.Menu, Notifications: host.Notifications, Search: host.Search})

	var targets []struct {
		addr string
		page page
	}
	for _, p := range all {
		if strings.Contains(p.path, "{slug}") {
			for _, one := range own.Pages {
				targets = append(targets, struct {
					addr string
					page page
				}{strings.Replace(p.path, "{slug}", one.Slug, 1), p})
			}
			continue
		}
		targets = append(targets, struct {
			addr string
			page page
		}{p.path, p})
		if p.path == "/notifications" {
			targets = append(targets, struct {
				addr string
				page page
			}{"/notifications?view=history", p})
		}
		if p.path == "/documents" {
			targets = append(targets, struct {
				addr string
				page page
			}{"/documents?review=missing", p})
		}
	}

	for _, target := range targets {
		t.Run(target.addr, func(t *testing.T) {
			before, err := state.Store().ChangeCursor()
			if err != nil {
				t.Fatal(err)
			}
			spy.reset()
			checks0, nVisits0 := notifs.checks.Load(), notifs.visits.Load()
			dVisits0 := dash.visits.Load()
			tAsks0, dAsks0 := txns.asks.Load(), docs.asks.Load()

			// Mirror webuitest.Open so HydrateSSR matches CashFlux's client-only boot while still
			// mounting the real shell.Frame around each page.
			started := rx.New(false)
			mux := router.New()
			mux.Layout(func(ctx context.Context, rc *router.Context, outlet h.Node) h.Node {
				return h.Div(h.If(started.Get, func(ctx context.Context) h.Node {
					return frame(ctx, rc, outlet)
				}), h.Div(h.ID("modal-root")))
			}, func(mux *router.Mux) {
				mux.Handle(target.page.path, target.page.page)
			})
			ui := app.New(mux,
				app.WithI18n(i18n.Config{DefaultLocale: "en", Supported: []string{"en"}, Bundle: bundle}),
				app.WithSetup(func(ctx context.Context) context.Context {
					return design.Provide(shell.WithMotion(ctx), &design.Runtime{
						Kernel:  host.Kernel,
						Commits: commits.Version(),
						Problem: func(err error) string { return kernelcopy.Problem(err, translate, saidDays) },
						Notices: func(notices []kernel.Notice) string { return kernelcopy.Notices(notices, translate, saidDays) },
					})
				}),
			)
			env := testkit.New(readonlyTB{t}, testkit.WithApp(ui))
			env.SetReducedMotion(true)
			dom := env.HydrateSSR(target.addr)
			started.Set(true)
			for range 10 {
				env.Flush()
				time.Sleep(15 * time.Millisecond)
			}
			_ = dom.HTML()

			after, err := state.Store().ChangeCursor()
			if err != nil {
				t.Fatal(err)
			}
			if got := spy.names(); len(got) > 0 {
				t.Errorf("opening %s committed commands: %v", target.addr, got)
			}
			if after != before {
				t.Errorf("opening %s advanced store cursor from %d to %d", target.addr, before, after)
			}
			if d := notifs.checks.Load() - checks0; d != 0 {
				t.Errorf("opening %s called notifications.Check %d times", target.addr, d)
			}
			if d := notifs.visits.Load() - nVisits0; d != 0 {
				t.Errorf("opening %s called notifications.Visit %d times", target.addr, d)
			}
			if d := dash.visits.Load() - dVisits0; d != 0 {
				t.Errorf("opening %s called dashboard.Visit %d times", target.addr, d)
			}
			if d := txns.asks.Load() - tAsks0; d != 0 {
				t.Errorf("opening %s called transactions.AskSmart %d times", target.addr, d)
			}
			if d := docs.asks.Load() - dAsks0; d != 0 {
				t.Errorf("opening %s called documents.AskSmart %d times", target.addr, d)
			}
		})
	}
}
