// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package transactions_test

import (
	"context"
	"fmt"
	"testing"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/router"
	"github.com/monstercameron/GoWebFrameWerks/web/observers"

	"github.com/monstercameron/GoWebFrameWidgets/ds"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/kernel/transactions"
	page "github.com/monstercameron/CashFlux/internal/webui/pages/transactions"
	"github.com/monstercameron/CashFlux/internal/webui/webuitest"
)

// tenYears adds 3,000 payments of ten years to the household, 36 of them in the first half of March.
func tenYears(tb testing.TB, app *webuitest.App) {
	tb.Helper()
	all := make([]domain.Transaction, 3000)
	for i := range all {
		name, category := fmt.Sprintf("Shop %c%c", 'A'+i/26%26, 'a'+i%26), "food"
		if i%9 == 0 {
			category = ""
		}
		ago := i * 6 / 5
		if i < 36 {
			ago = i / 3
		}
		all[i] = domain.Transaction{ID: fmt.Sprintf("n%04d", i), AccountID: "checking", Date: march(13).AddDate(0, 0, -ago), Payee: name, Desc: name, Amount: usd(int64(-100 - i)), CategoryID: category}
	}
	kerneltest.Seed(tb, app.Fixture, kernel.Transactions, all...)
}

// onPhone draws the page in a narrow window.
func onPhone(area transactions.API) router.PageFunc {
	window, build := observers.NewMocks(), page.Page(area)
	window.SetMediaQuery(ds.BelowMD, true)
	return func(ctx context.Context, rc *router.Context) h.Node {
		return build(observers.WithMocks(ctx, window), rc)
	}
}

// BenchmarkOpenPage opens the page on a phone with 3,000 transactions, until the list and the strip of the
// month are there. What the kernel worked out stays, so that this is the page.
func BenchmarkOpenPage(b *testing.B) {
	for name, address := range map[string]string{"list": "/transactions", "record": "/transactions?open=wage"} {
		b.Run(name, func(b *testing.B) {
			app := household(b)
			tenYears(b, app)
			// The app does not check after each query that nobody changed what it returned.
			k, err := kernel.New(kernel.Config{Storage: app.Store, Clock: app.Clock, Identity: app.Identity})
			if err != nil {
				b.Fatal(err)
			}
			area := transactions.New(k)
			open := func() {
				s := app.Open(b, "/transactions", address, onPhone(area), page.Copy)
				s.WaitFor("the list and the strip", func() bool {
					return len(s.QueryAll("[data-row=n0010]")) > 0 && has(s, "What you spent on each day")() && (name == "list" || len(s.QueryAll("[role=dialog] dl")) > 0)
				})
			}
			open()
			b.ReportAllocs()
			b.ResetTimer()
			for range b.N {
				open()
			}
		})
	}
}

// BenchmarkTapRecord opens the page once on a phone with 3,000 transactions and measures tapping
// a payment row to open its drawer, then closing it again.
func BenchmarkTapRecord(b *testing.B) {
	app := household(b)
	tenYears(b, app)
	k, err := kernel.New(kernel.Config{Storage: app.Store, Clock: app.Clock, Identity: app.Identity})
	if err != nil {
		b.Fatal(err)
	}
	area := transactions.New(k)
	s := app.Open(b, "/transactions", "/transactions", onPhone(area), page.Copy)
	s.WaitFor("the list and the strip", func() bool {
		return len(s.QueryAll("[data-row=n0010]")) > 0 && has(s, "What you spent on each day")()
	})
	tap := func() {
		link := s.QueryAll("[data-row=n0010] a")[0]
		s.User.Click(link)
		s.WaitFor("the drawer", func() bool {
			return len(s.QueryAll("[role=dialog] dl")) > 0
		})
	}
	closeDrawer := func() {
		s.Press("button", "Close")
		s.WaitFor("drawer closed", func() bool {
			return len(s.QueryAll("[role=dialog] dl")) == 0
		})
	}
	tap()
	closeDrawer()
	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		tap()
		b.StopTimer()
		closeDrawer()
		b.StartTimer()
	}
}
