// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package rules_test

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
	"github.com/monstercameron/CashFlux/internal/kernel/rules"
	"github.com/monstercameron/CashFlux/internal/money"
	engine "github.com/monstercameron/CashFlux/internal/rules"
	page "github.com/monstercameron/CashFlux/internal/webui/pages/rules"
	"github.com/monstercameron/CashFlux/internal/webui/webuitest"
)

func onPhone(api rules.API) router.PageFunc {
	window, build := observers.NewMocks(), page.Page(api)
	window.SetMediaQuery(ds.BelowMD, true)
	return func(ctx context.Context, rc *router.Context) h.Node {
		return build(observers.WithMocks(ctx, window), rc)
	}
}

func seedLargeRules(tb testing.TB) (*webuitest.App, rules.API) {
	tb.Helper()
	app := webuitest.New(tb)
	kerneltest.Seed(tb, app.Fixture, kernel.Accounts, domain.Account{ID: "bank", Name: "Checking", Currency: "USD"})
	kerneltest.Seed(tb, app.Fixture, kernel.Categories,
		domain.Category{ID: "out", Name: "Eating out", Kind: domain.KindExpense},
		domain.Category{ID: "ride", Name: "Getting around", Kind: domain.KindExpense},
		domain.Category{ID: "food", Name: "Groceries", Kind: domain.KindExpense},
	)
	var rs []engine.Rule
	for i := range 20 {
		rs = append(rs, engine.Rule{
			ID: fmt.Sprintf("r-%02d", i), Match: fmt.Sprintf("Shop %02d", i),
			SetCategoryID: "food", Order: i,
		})
	}
	kerneltest.Seed(tb, app.Fixture, kernel.Rules, rs...)
	txns := make([]domain.Transaction, 3000)
	for i := range txns {
		cat := "food"
		if i%12 == 0 {
			cat = ""
		}
		txns[i] = domain.Transaction{
			ID: fmt.Sprintf("t-%04d", i), AccountID: "bank",
			Date:  day(18).AddDate(0, 0, -(i * 3650 / 3000)),
			Payee: fmt.Sprintf("Shop %02d", i%30), Desc: fmt.Sprintf("Shop %02d", i%30),
			CategoryID: cat, Amount: money.New(-int64(500+i%4000), "USD"),
		}
	}
	kerneltest.Seed(tb, app.Fixture, kernel.Transactions, txns...)
	k, err := kernel.New(kernel.Config{Storage: app.Store, Clock: app.Clock, Identity: app.Identity})
	if err != nil {
		tb.Fatal(err)
	}
	return app, rules.New(k)
}

func BenchmarkTapFileThem(b *testing.B) {
	app, api := seedLargeRules(b)
	s := app.Open(b, "/rules", "/rules", onPhone(api), page.Copy)
	s.WaitFor("File them link", has(s, "File them"))

	tap := func() {
		s.Press("link", "File them")
		s.WaitFor("drawer form", func() bool {
			return len(s.QueryAll(`[role="dialog"] button[type="submit"]`)) > 0
		})
	}
	closeDrawer := func() {
		s.Press("button", "Close")
		s.WaitFor("drawer closed", closed(s))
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
