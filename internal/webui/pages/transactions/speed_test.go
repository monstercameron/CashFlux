// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package transactions_test

import (
	"context"
	"errors"
	"fmt"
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
	"github.com/monstercameron/CashFlux/internal/kernel/transactions"
	page "github.com/monstercameron/CashFlux/internal/webui/pages/transactions"
	"github.com/monstercameron/CashFlux/internal/webui/webuitest"
)

type spyTxnAPI struct {
	transactions.API
	mu    sync.Mutex
	calls []string
}

func (s *spyTxnAPI) record(call string) {
	s.mu.Lock()
	s.calls = append(s.calls, call)
	s.mu.Unlock()
}

func (s *spyTxnAPI) snapshot() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]string, len(s.calls))
	copy(out, s.calls)
	return out
}

func (s *spyTxnAPI) Page(ctx context.Context, view transactions.View) (transactions.Page, error) {
	s.record(fmt.Sprintf("Page(limit=%d,by=%s)", view.Limit, view.By))
	return s.API.Page(ctx, view)
}

func (s *spyTxnAPI) Calendar(ctx context.Context, view transactions.View) (transactions.Calendar, error) {
	s.record("Calendar()")
	return s.API.Calendar(ctx, view)
}

func (s *spyTxnAPI) Review(ctx context.Context, view transactions.View) (transactions.Review, error) {
	s.record("Review()")
	return s.API.Review(ctx, view)
}

func (s *spyTxnAPI) Transaction(ctx context.Context, id string) (transactions.Details, error) {
	s.record("Transaction(" + id + ")")
	return s.API.Transaction(ctx, id)
}

func (s *spyTxnAPI) Sum(ctx context.Context, view transactions.View, ids []string) (transactions.Answer, error) {
	s.record(fmt.Sprintf("Sum(%d)", len(ids)))
	return s.API.Sum(ctx, view, ids)
}

func TestOpenCallsAndElements(t *testing.T) {
	app := household(t)
	tenYears(t, app)
	k, err := kernel.New(kernel.Config{Storage: app.Store, Clock: app.Clock, Identity: app.Identity})
	if err != nil {
		t.Fatal(err)
	}
	spy := &spyTxnAPI{API: transactions.New(k)}
	s := app.Open(t, "/transactions", "/transactions", onPhone(spy), page.Copy)
	s.WaitFor("the list and the strip", func() bool {
		return len(s.QueryAll("[data-row=n0010]")) > 0 && has(s, "What you spent on each day")()
	})
	t.Logf("transactions open: calls=%v elements=%d rows=%d groups=%d",
		spy.snapshot(), len(s.QueryAll("*")), len(s.QueryAll("[data-row]")), len(s.QueryAll("[data-group]")))
}

type fastTxnService interface {
	transactions.API
	PageWithStrip(ctx context.Context, view transactions.View, withStrip, skipChoices bool) (transactions.Page, transactions.Calendar, error)
	FilterChoices(ctx context.Context) (transactions.Choices, error)
}

type spyFastTxnAPI struct {
	spyTxnAPI
	fast          fastTxnService
	pageCalled    chan struct{}
	pageGate      chan struct{}
	pageErr       error
	choicesCalled chan struct{}
	choicesGate   chan struct{}
}

func (s *spyFastTxnAPI) PageWithStrip(ctx context.Context, view transactions.View, withStrip, skipChoices bool) (transactions.Page, transactions.Calendar, error) {
	s.record(fmt.Sprintf("PageWithStrip(strip=%v,skipChoices=%v)", withStrip, skipChoices))
	if s.pageCalled != nil {
		select {
		case <-s.pageCalled:
		default:
			close(s.pageCalled)
		}
	}
	if s.pageGate != nil {
		select {
		case <-s.pageGate:
		case <-ctx.Done():
			return transactions.Page{}, transactions.Calendar{}, ctx.Err()
		}
	}
	if s.pageErr != nil {
		return transactions.Page{}, transactions.Calendar{}, s.pageErr
	}
	return s.fast.PageWithStrip(ctx, view, withStrip, skipChoices)
}

func (s *spyFastTxnAPI) FilterChoices(ctx context.Context) (transactions.Choices, error) {
	s.record("FilterChoices()")
	if s.choicesCalled != nil {
		select {
		case <-s.choicesCalled:
		default:
			close(s.choicesCalled)
		}
	}
	if s.choicesGate != nil {
		select {
		case <-s.choicesGate:
		case <-ctx.Done():
			return transactions.Choices{}, ctx.Err()
		}
	}
	return s.fast.FilterChoices(ctx)
}

func TestOpenUsesCombinedMonthQueryAndDefersChoices(t *testing.T) {
	app := household(t)
	tenYears(t, app)
	k, err := kernel.New(kernel.Config{Storage: app.Store, Clock: app.Clock, Identity: app.Identity})
	if err != nil {
		t.Fatal(err)
	}
	raw := transactions.New(k).(fastTxnService)
	spy := &spyFastTxnAPI{spyTxnAPI: spyTxnAPI{API: raw}, fast: raw}
	s := app.Open(t, "/transactions", "/transactions", onPhone(spy), page.Copy)
	s.WaitFor("the list and the strip", func() bool {
		return len(s.QueryAll("[data-row=n0010]")) > 0 && has(s, "What you spent on each day")()
	})
	calls := spy.snapshot()
	var combined, cal, choices int
	for _, c := range calls {
		switch c {
		case "PageWithStrip(strip=true,skipChoices=true)":
			combined++
		case "Calendar()":
			cal++
		case "FilterChoices()":
			choices++
		}
	}
	if combined == 0 || cal != 0 || choices != 0 {
		t.Fatalf("unexpected open calls: %v (combined=%d cal=%d choices=%d)", calls, combined, cal, choices)
	}
	// Opening the filter drawer loads FilterChoices lazily and populates options.
	s.Press("button", "Filters")
	s.WaitFor("filter choices loaded", has(s, "Groceries", "Everyday Checking"))
	calls = spy.snapshot()
	foundChoices := false
	for _, c := range calls {
		if c == "FilterChoices()" {
			foundChoices = true
		}
	}
	if !foundChoices {
		t.Fatalf("opening Filters did not call FilterChoices: %v", calls)
	}
}

// TestFilterDrawerWaitsForDeferredChoices verifies the Filters drawer stays closed until deferred
// FilterChoices resolve so Account and Member options never appear mid-open and push Amount down.
func TestFilterDrawerWaitsForDeferredChoices(t *testing.T) {
	app := household(t)
	k, err := kernel.New(kernel.Config{Storage: app.Store, Clock: app.Clock, Identity: app.Identity})
	if err != nil {
		t.Fatal(err)
	}
	raw := transactions.New(k).(fastTxnService)
	spy := &spyFastTxnAPI{
		spyTxnAPI:     spyTxnAPI{API: raw},
		fast:          raw,
		choicesCalled: make(chan struct{}),
		choicesGate:   make(chan struct{}),
	}
	defer func() {
		select {
		case <-spy.choicesGate:
		default:
			close(spy.choicesGate)
		}
	}()
	s := app.Open(t, "/transactions", "/transactions", onPhone(spy), page.Copy)
	s.WaitFor("transactions loaded", has(s, "What you spent on each day"))

	s.Press("button", "Filters")
	select {
	case <-spy.choicesCalled:
	case <-time.After(2 * time.Second):
		t.Fatal("FilterChoices was not called when opening Filters")
	}
	s.Flush()
	if len(s.QueryAll(`[role="dialog"]`)) != 0 {
		t.Fatal("Filters drawer opened before FilterChoices finished, which shifts controls down when options arrive")
	}
	close(spy.choicesGate)
	s.WaitFor("drawer opens with choices ready", func() bool {
		return len(s.QueryAll(`[role="dialog"]`)) == 1 && has(s, "Groceries", "Everyday Checking")()
	})
}

// TestOpeningStaysPendingWhileInitialPageLoads ensures Transactions marks its opening as Pending
// while the first read is in flight instead of flashing "0 transactions" and shifting Scope down
// +45 px on desktop once the real answer arrives (F-8).
func TestOpeningStaysPendingWhileInitialPageLoads(t *testing.T) {
	app := household(t)
	k, err := kernel.New(kernel.Config{Storage: app.Store, Clock: app.Clock, Identity: app.Identity})
	if err != nil {
		t.Fatal(err)
	}
	raw := transactions.New(k).(fastTxnService)
	spy := &spyFastTxnAPI{
		spyTxnAPI:  spyTxnAPI{API: raw},
		fast:       raw,
		pageCalled: make(chan struct{}),
		pageGate:   make(chan struct{}),
	}
	defer func() {
		select {
		case <-spy.pageGate:
		default:
			close(spy.pageGate)
		}
	}()
	s := app.Open(t, "/transactions", "/transactions", page.Page(spy), page.Copy)
	select {
	case <-spy.pageCalled:
	case <-time.After(2 * time.Second):
		t.Fatal("PageWithStrip was not called")
	}
	s.Flush()
	if len(s.QueryAll(`[data-pending="true"]`)) != 1 {
		t.Fatal("expected Pending opening reservation while Transactions loads")
	}
	if has(s, "0 transactions")() {
		t.Fatal("Transactions flashed 0 transactions before initial read completed")
	}
	close(spy.pageGate)
	s.WaitFor("real opening loaded", func() bool {
		return len(s.QueryAll(`[data-pending="true"]`)) == 0 && len(s.QueryAll("[data-answer]")) == 1
	})
}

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

// The room for an answer goes when none will come, or the reason would stand below a hole.
func TestAFailedLoadKeepsNoRoomForAnAnswer(t *testing.T) {
	app := household(t)
	k, err := kernel.New(kernel.Config{Storage: app.Store, Clock: app.Clock, Identity: app.Identity})
	if err != nil {
		t.Fatal(err)
	}
	raw := transactions.New(k).(fastTxnService)
	s := app.Open(t, "/transactions", "/transactions", page.Page(&spyFastTxnAPI{spyTxnAPI: spyTxnAPI{API: raw}, fast: raw, pageErr: errors.New("disk")}), page.Copy)
	s.WaitFor("the reason", has(s, "Try again"))
	if got := len(s.QueryAll(`[data-pending="true"]`)); got != 0 {
		t.Errorf("%d answers still keep their room", got)
	}
}
