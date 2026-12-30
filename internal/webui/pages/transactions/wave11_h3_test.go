// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package transactions_test

import (
	"context"
	"slices"
	"strings"
	"sync"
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

type exportCall struct {
	view transactions.View
	ids  []string
}

type exportSpy struct {
	transactions.API
	mu            sync.Mutex
	exports       []exportCall
	reviewStarted chan struct{}
	reviewGate    chan struct{}
	gateOnce      bool
	emptyReview   bool
}

func (e *exportSpy) Export(ctx context.Context, view transactions.View, ids []string) (transactions.File, error) {
	e.mu.Lock()
	e.exports = append(e.exports, exportCall{view: view, ids: slices.Clone(ids)})
	e.mu.Unlock()
	return transactions.File{Name: "test.csv", MIME: "text/csv", Data: []byte("ok\n")}, nil
}

func (e *exportSpy) Review(ctx context.Context, view transactions.View) (transactions.Review, error) {
	e.mu.Lock()
	gate := e.reviewGate
	started := e.reviewStarted
	empty := e.emptyReview
	shouldGate := gate != nil && !e.gateOnce
	if shouldGate {
		e.gateOnce = true
	}
	e.mu.Unlock()
	if shouldGate {
		if started != nil {
			close(started)
		}
		<-gate
	}
	if empty {
		return transactions.Review{}, nil
	}
	return e.API.Review(ctx, view)
}

func (e *exportSpy) snapshot() []exportCall {
	e.mu.Lock()
	defer e.mu.Unlock()
	return slices.Clone(e.exports)
}

func (e *exportSpy) armReviewGate() (started, release chan struct{}) {
	started, release = make(chan struct{}), make(chan struct{})
	e.mu.Lock()
	e.reviewStarted = started
	e.reviewGate = release
	e.gateOnce = false
	e.mu.Unlock()
	return started, release
}

func clickHeaderDownload(s *webuitest.Screen) {
	s.User.Click(s.QueryAll("header button[aria-haspopup=menu]")[0])
	s.Press("menuitem", "Download")
	s.Rest()
}

func TestDownloadInReviewNeverExportsFullLedgerWhileLoadingOrStale(t *testing.T) {
	t.Run("listing sheet still shown while navigating to review", func(t *testing.T) {
		spy := &exportSpy{API: page.Example()}
		s := open(t, spy, "/transactions")
		s.WaitFor("list loaded", has(s, "Greenleaf Foods"))

		started, release := spy.armReviewGate()
		s.Router().Navigate("/transactions?review=waiting")
		<-started

		clickHeaderDownload(s)
		if got := spy.snapshot(); len(got) != 0 {
			close(release)
			t.Fatalf("Download during Review load exported %+v, want none", got)
		}

		close(release)
		s.WaitFor("review loaded", has(s, "Corner Market"))
		clickHeaderDownload(s)
		s.WaitFor("review export", func() bool { return len(spy.snapshot()) == 1 })
		got := spy.snapshot()[0]
		if len(got.ids) == 0 {
			t.Fatalf("Review export called with nil/empty IDs, want waiting review IDs")
		}
	})

	t.Run("stale review sheet with different query words while next review loads", func(t *testing.T) {
		spy := &exportSpy{API: page.Example()}
		s := open(t, spy, "/transactions?review=waiting")
		s.WaitFor("review loaded", has(s, "Corner Market"))

		started, release := spy.armReviewGate()
		s.Router().Navigate("/transactions?review=transfers")
		<-started

		clickHeaderDownload(s)
		if got := spy.snapshot(); len(got) != 0 {
			close(release)
			t.Fatalf("Download during Review query transition exported %+v, want none", got)
		}
		close(release)
	})

	t.Run("empty review exports nothing", func(t *testing.T) {
		spy := &exportSpy{API: page.Example(), emptyReview: true}
		s := open(t, spy, "/transactions?review=waiting")
		s.WaitFor("review loaded", has(s, "Everything is filed"))

		clickHeaderDownload(s)
		if got := spy.snapshot(); len(got) != 0 {
			t.Fatalf("Download on empty Review exported %+v, want none", got)
		}
	})
}

func TestSideFilterPassesViewAndShowsRemovableChip(t *testing.T) {
	f := examples()
	s := open(t, f, "/transactions?category=none&side=spending")
	s.WaitFor("side passed to Page", func() bool {
		return slices.ContainsFunc(told(f, &f.asked), func(v transactions.View) bool {
			return v.Side == transactions.SideSpending
		})
	})
	s.WaitFor("spending chip shown", has(s, "Spending"))

	// Removing the chip clears side from the URL while preserving category=none.
	s.Press("button", "Remove Side: Spending")
	s.WaitFor("side removed from URL", func() bool {
		return s.Router().PeekQuery("side") == "" && s.Router().PeekQuery("category") == "none"
	})
}

func TestBulkChangeHidesCategoryWhenAdjustmentIsYes(t *testing.T) {
	f := examples()
	s := open(t, f, "/transactions?account=checking")
	s.WaitFor("list loaded", has(s, "Northgate Property Management"))
	s.Press("button", "Select")
	s.Press("button", "Select all 6")
	s.Press("button", "Change")
	s.WaitFor("the form", has(s, "Change 6 transactions"))

	cat := s.Field("Category")
	if cat == nil {
		t.Fatal("Category field should be visible when adjustment is Leave as it is")
	}
	// Choose a category, reports, and money back first before switching adjustment to Yes.
	catID, _ := cat.Attr("id")
	catOpts := s.QueryAll("#" + catID + " option")
	if len(catOpts) < 2 {
		t.Fatalf("expected at least 2 category options, got %d", len(catOpts))
	}
	catVal, _ := catOpts[1].Attr("value")
	cat.Change(catVal)
	leftOutNo := s.QueryAll(`[id$="-leftOut"] input[type="radio"][value="no"]`)
	moneyBackYes := s.QueryAll(`[id$="-moneyBack"] input[type="radio"][value="yes"]`)
	if len(leftOutNo) != 1 || len(moneyBackYes) != 1 {
		t.Fatalf("expected leftOut=no (%d) and moneyBack=yes (%d) radios", len(leftOutNo), len(moneyBackYes))
	}
	s.User.Click(leftOutNo[0])
	s.User.Click(moneyBackYes[0])

	// Select Yes in the Balance or market adjustment radio group.
	adjRadios := s.QueryAll(`[id$="-adjustment"] input[type="radio"][value="yes"]`)
	if len(adjRadios) != 1 {
		t.Fatalf("found %d Yes radios for adjustment field, want 1", len(adjRadios))
	}
	s.User.Click(adjRadios[0])

	s.WaitFor("adjustment help text", has(s, "Balance adjustments have no category, are always left out of reports, and cannot be marked as money back."))
	if cats := s.QueryAll(`select[id$="-category"]`); len(cats) != 0 {
		t.Errorf("Category field remained in DOM (%d) when Balance or market adjustment = Yes", len(cats))
	}

	s.WaitFor("preview reflects adjustment", func() bool {
		return slices.ContainsFunc(told(f, &f.previewed), func(c transactions.Change) bool {
			return c.Adjustment != nil && *c.Adjustment
		})
	})
	press(t, s, "Save changes")
	s.WaitFor("the change", func() bool { return len(told(f, &f.change)) == 1 })
	got := told(f, &f.change)[0]
	if got.Adjustment == nil || !*got.Adjustment {
		t.Fatalf("Adjustment = %v, want true", got.Adjustment)
	}
	if got.CategoryID != nil || got.LeftOut != nil || got.MoneyBack != nil {
		t.Fatalf("submitted Change leaked hidden adjustment fields: CategoryID=%v LeftOut=%v MoneyBack=%v", got.CategoryID, got.LeftOut, got.MoneyBack)
	}
}

func openWithMedia(t *testing.T, belowMD, atLG, inSteps bool) *webuitest.Screen {
	t.Helper()
	window := observers.NewMocks()
	window.SetMediaQuery(ds.BelowMD, belowMD)
	window.SetMediaQuery(ds.AtLG, atLG)
	app := webuitest.New(t)
	app.InSteps = inSteps
	build := page.Page(page.Example())
	return app.Open(t, "/transactions", "/transactions", func(ctx context.Context, rc *router.Context) h.Node {
		return build(observers.WithMocks(ctx, window), rc)
	}, page.Copy)
}

func TestStripFoldedOnPhoneAndOpenOnDesktop(t *testing.T) {
	t.Run("phone wraps strip in folded disclosure", func(t *testing.T) {
		s := openWithMedia(t, true, false, false)

		s.WaitFor("daily spending disclosure", func() bool {
			return len(s.QueryAll("details#days-disclosure")) == 1
		})
		details := s.QueryAll("details#days-disclosure")[0]
		if _, isOpen := details.Attr("open"); isOpen {
			t.Fatalf("phone strip disclosure is open by default, want folded")
		}
		if quiet, _ := details.Attr("data-quiet"); quiet != "true" {
			t.Fatalf("phone strip disclosure data-quiet = %q, want true", quiet)
		}
		summary := s.QueryAll("details#days-disclosure > summary")[0]
		if got := strings.TrimSpace(summary.Text()); got != "Daily spending" {
			t.Fatalf("disclosure summary = %q, want %q", got, "Daily spending")
		}
		if len(s.QueryAll("details#days-disclosure [data-day]")) != 31 {
			t.Fatalf("expected 31 strip days mounted inside disclosure in non-stepped mode, got %d", len(s.QueryAll("details#days-disclosure [data-day]")))
		}
	})

	t.Run("phone stepped mode defers strip body until opened", func(t *testing.T) {
		s := openWithMedia(t, true, false, true)
		s.WaitFor("daily spending disclosure", func() bool {
			return len(s.QueryAll("details#days-disclosure")) == 1
		})
		s.Rest()
		if len(s.QueryAll("details#days-disclosure [data-day]")) != 0 {
			t.Fatalf("stepped phone strip disclosure mounted body while closed, want lazy")
		}
	})

	t.Run("tablet renders strip directly without disclosure", func(t *testing.T) {
		s := openWithMedia(t, false, false, false)
		s.WaitFor("strip rendered directly", func() bool {
			return len(s.QueryAll("[data-day]")) > 0
		})
		if len(s.QueryAll("details#days-disclosure")) != 0 {
			t.Fatalf("tablet should render daily spending strip directly without disclosure wrapper")
		}
	})

	t.Run("desktop renders strip directly without disclosure", func(t *testing.T) {
		app := webuitest.New(t)
		kerneltest.Seed(t, app.Fixture, kernel.Accounts,
			domain.Account{ID: "chk", Name: "Checking", Type: domain.TypeChecking, Class: domain.ClassAsset, Currency: "USD", OpeningBalance: usd(5_000_00)},
		)
		kerneltest.Seed(t, app.Fixture, kernel.Categories,
			domain.Category{ID: "food", Name: "Groceries", Kind: domain.KindExpense},
		)
		kerneltest.Seed(t, app.Fixture, kernel.Transactions,
			domain.Transaction{ID: "exp", AccountID: "chk", CategoryID: "food", Date: march(6), Payee: "Fresh Mart", Amount: usd(-60_00), Reviewed: true},
		)
		s := wide(t, transactions.New(app.Kernel), "/transactions")
		s.WaitFor("strip rendered directly", func() bool {
			return len(s.QueryAll("[data-day]")) > 0
		})
		if len(s.QueryAll("details#days-disclosure")) != 0 {
			t.Fatalf("desktop should render daily spending strip directly without disclosure wrapper")
		}
	})
}
