// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package recurring_test

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/router"
	"github.com/monstercameron/GoWebFrameWerks/web/observers"

	"github.com/monstercameron/GoWebFrameWidgets/ds"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/kernel/recurring"
	page "github.com/monstercameron/CashFlux/internal/webui/pages/recurring"
	"github.com/monstercameron/CashFlux/internal/webui/webuitest"
)

type spyRecurringAPI struct {
	recurring.API
	mu    sync.Mutex
	calls []string
}

func (s *spyRecurringAPI) record(call string) {
	s.mu.Lock()
	s.calls = append(s.calls, call)
	s.mu.Unlock()
}

func (s *spyRecurringAPI) snapshot() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]string, len(s.calls))
	copy(out, s.calls)
	return out
}

func (s *spyRecurringAPI) Page(ctx context.Context, view recurring.View) (recurring.Page, error) {
	s.record(fmt.Sprintf("Page(skipReview=%t,skipGroups=%t,skipAgenda=%t)", view.SkipReview, view.SkipGroups, view.SkipAgenda))
	return s.API.Page(ctx, view)
}

func (s *spyRecurringAPI) Review(ctx context.Context) (recurring.Review, error) {
	s.record("Review()")
	return s.API.Review(ctx)
}

func (s *spyRecurringAPI) Choices(ctx context.Context) (recurring.Choices, error) {
	s.record("Choices()")
	return s.API.Choices(ctx)
}

func (s *spyRecurringAPI) Item(ctx context.Context, id string) (recurring.Detail, error) {
	s.record("Item(" + id + ")")
	return s.API.Item(ctx, id)
}

func (s *spyRecurringAPI) ItemOn(ctx context.Context, id string, day time.Time) (recurring.Detail, error) {
	s.record(fmt.Sprintf("ItemOn(%s,%s)", id, day.Format(time.DateOnly)))
	return s.API.ItemOn(ctx, id, day)
}

func (s *spyRecurringAPI) CancelItem(ctx context.Context, id string) (kernel.Receipt, error) {
	s.record("CancelItem(" + id + ")")
	return s.API.CancelItem(ctx, id)
}

func (s *spyRecurringAPI) Form(ctx context.Context, id string) (recurring.Form, error) {
	s.record("Form(" + id + ")")
	return s.API.Form(ctx, id)
}

func (s *spyRecurringAPI) Later(ctx context.Context) ([]recurring.LaterDay, error) {
	s.record("Later()")
	return s.API.Later(ctx)
}

func onPhone(area recurring.API) router.PageFunc {
	window, build := observers.NewMocks(), page.Page(area)
	window.SetMediaQuery(ds.BelowMD, true)
	return func(ctx context.Context, rc *router.Context) h.Node {
		return build(observers.WithMocks(ctx, window), rc)
	}
}

func seedLargeRecurringApp(tb testing.TB, txnCount int) (*webuitest.App, recurring.API) {
	tb.Helper()
	app := webuitest.New(tb)
	checking := domain.Account{
		ID: "checking", Name: "Everyday Checking", Type: domain.TypeChecking, Class: domain.ClassAsset,
		OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared, Currency: "USD", OpeningBalance: usd(4200_00),
	}
	card := domain.Account{
		ID: "card", Name: "Sapphire Card", Type: domain.TypeCreditCard, Class: domain.ClassLiability,
		LiabilitySign: domain.LiabilityNegativeOwed, OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared,
		Currency: "USD", OpeningBalance: usd(-612_40), MinPayment: usd(35_00), DueDayOfMonth: 5,
	}
	kerneltest.Seed(tb, app.Fixture, kernel.Accounts, checking, card)
	kerneltest.Seed(tb, app.Fixture, kernel.Categories, domain.Category{ID: "subscriptions", Name: "Subscriptions", Kind: domain.KindExpense})
	kerneltest.Seed(tb, app.Fixture, kernel.Recurring, bills()...)
	all := make([]domain.Transaction, txnCount)
	for i := range all {
		payee := fmt.Sprintf("Shop %d", i%60)
		all[i] = domain.Transaction{
			ID: fmt.Sprintf("rtx-%05d", i), AccountID: "checking", Date: day(3, 18).AddDate(0, 0, -(i * 6 / 5)),
			Payee: payee, Desc: payee, Amount: usd(-int64(500 + (i%50)*100)), CategoryID: "subscriptions", Cleared: true,
		}
	}
	kerneltest.Seed(tb, app.Fixture, kernel.Transactions, all...)
	k, err := kernel.New(kernel.Config{Storage: app.Store, Clock: app.Clock, Identity: app.Identity})
	if err != nil {
		tb.Fatal(err)
	}
	return app, recurring.New(k)
}

func TestOpenCallsAndElements(t *testing.T) {
	app, base := seedLargeRecurringApp(t, 3000)
	spy := &spyRecurringAPI{API: base}
	s := app.Open(t, "/recurring", "/recurring", onPhone(spy), page.Copy)
	s.WaitFor("recurring rows", func() bool {
		return strings.Contains(s.Text(), "City Power") && len(s.QueryAll("[data-row]")) > 0
	})
	s.Flush()
	t.Logf("recurring open: calls=%v elements=%d rows=%d", spy.snapshot(), len(s.QueryAll("*")), len(s.QueryAll("[data-row]")))
}

func BenchmarkOpenPage(b *testing.B) {
	app, area := seedLargeRecurringApp(b, 3000)
	run := func() {
		s := app.Open(b, "/recurring", "/recurring", onPhone(area), page.Copy)
		s.WaitFor("recurring rows", func() bool {
			return strings.Contains(s.Text(), "City Power") && len(s.QueryAll("[data-row]")) > 0
		})
	}
	run()
	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		run()
	}
}
