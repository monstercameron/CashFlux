// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package budgets_test

import (
	"context"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/router"
	"github.com/monstercameron/GoWebFrameWerks/testkit"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/budgets"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/webui/design"
	page "github.com/monstercameron/CashFlux/internal/webui/pages/budgets"
)

type spyOfferAPI struct {
	budgets.API
	mu   sync.Mutex
	days []time.Time
}

func (s *spyOfferAPI) CoverOffer(ctx context.Context, ask budgets.CoverAsk) (budgets.CoverOffer, error) {
	s.mu.Lock()
	s.days = append(s.days, ask.Day)
	s.mu.Unlock()
	return s.API.CoverOffer(ctx, ask)
}

func (s *spyOfferAPI) Cover(ctx context.Context, cover budgets.Cover) (kernel.Receipt, error) {
	s.mu.Lock()
	s.days = append(s.days, cover.Day)
	s.mu.Unlock()
	return s.API.Cover(ctx, cover)
}

func (s *spyOfferAPI) recorded() []time.Time {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]time.Time, len(s.days))
	copy(out, s.days)
	return out
}

func TestCoverAnchorsOnTodayInLiveMonth(t *testing.T) {
	app, baseAPI := household(t)
	today := app.Kernel.Today()
	spy := &spyOfferAPI{API: baseAPI}

	// Cover all during the live month should pass today, not the 1st.
	s := open(t, app, spy, "/budgets?cover=all")
	s.WaitFor("cover all drawer", func() bool { return len(s.QueryAll(`[role="dialog"]`)) > 0 })
	days := spy.recorded()
	if len(days) == 0 {
		t.Fatal("CoverOffer was not called for cover=all")
	}
	if !days[0].Equal(today) {
		t.Errorf("cover=all passed day %s, want today %s", days[0].Format("2006-01-02"), today.Format("2006-01-02"))
	}

	// Move money on a monthly budget during the live month should also pass today.
	spy2 := &spyOfferAPI{API: baseAPI}
	s2 := open(t, app, spy2, "/budgets?cover=food")
	s2.WaitFor("cover food drawer", has(s2, "Move money to Food"))
	days2 := spy2.recorded()
	if len(days2) == 0 {
		t.Fatal("CoverOffer was not called for cover=food")
	}
	if !days2[0].Equal(today) {
		t.Errorf("cover=food passed day %s, want today %s", days2[0].Format("2006-01-02"), today.Format("2006-01-02"))
	}
}

func TestAddBudgetCurrencySwitchDoesNotScaleUSDToJPY(t *testing.T) {
	app, api := household(t)
	if _, err := app.Fixture.Do(t.Context(), kernel.Command{Name: "test.jpy", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
		h, err := kernel.Settings(tx)
		if err != nil {
			return err
		}
		h.FXRates = currency.Quotes(map[string]float64{"JPY": 150})
		return kernel.PutSettings(tx, h)
	}}); err != nil {
		t.Fatal(err)
	}

	s := open(t, app, api, "/budgets?open=new")
	s.WaitFor("add form", has(s, "More choices", "Amount"))
	enter(s, "Amount", "100.50")
	inDrawer(s, "More choices")
	s.WaitFor("currency choice", has(s, "Currency", "JPY"))
	s.Press("radio", "JPY")
	s.WaitFor("reread in JPY", func() bool {
		val := s.Field("Amount").Value()
		return val != "10050"
	})
	if got := s.Field("Amount").Value(); got == "10050" || strings.Contains(got, "10,050") {
		t.Fatalf("USD 100.50 was multiplied by 100 into JPY %q", got)
	}

	// Whole dollar amount $20.00 cleanly becomes 20 in JPY.
	enter(s, "Amount", "20.00")
	s.Press("radio", "USD")
	s.WaitFor("back to USD", func() bool { return s.Field("Amount").Value() != "" })
	s.Press("radio", "JPY")
	s.WaitFor("20 in JPY", func() bool { return s.Field("Amount").Value() == "20" })
}

func TestPlanNextMonthDirtyGuardMarksUnsavedAndBlocksEsc(t *testing.T) {
	app, api := household(t)
	var rt *design.Runtime
	base := page.Page(api)
	wrapped := func(ctx context.Context, rc *router.Context) h.Node {
		rt = design.Use(ctx)
		return base(ctx, rc)
	}
	s := app.Open(t, "/budgets", "/budgets?open=plan&month=2026-04", wrapped, page.Copy)
	s.WaitFor("plan drawer", has(s, "Save the plan", "This gives out"))
	if rt.Unsaved() {
		t.Fatal("fresh plan drawer reported unsaved changes")
	}
	s.Find("textbox", "Amount for Food").Input("650")
	s.WaitFor("updated total", has(s, "$2,100"))
	if !rt.Unsaved() {
		t.Fatal("edited plan drawer did not register dirty state")
	}

	// Pressing Escape on a dirty drawer calls router.GuardDirty; without confirming leave the drawer stays open.
	s.DispatchDocumentEventData("keydown", testkit.EventData{Key: "Escape"})
	time.Sleep(100 * time.Millisecond)
	if len(s.QueryAll(`[role="dialog"]`)) == 0 {
		t.Error("Escape closed dirty Plan next month drawer without guarding unsaved changes")
	}
}

func TestMoveMoneyZeroOrNegativeNeverShowsStaleGives(t *testing.T) {
	app, api := household(t)
	spare(t, app)
	// Seed a tiny overage on food in Feb so the drawer opens with a positive offer first.
	kerneltest.Seed(t, app.Fixture, kernel.Transactions,
		domain.Transaction{ID: "tiny-over", Date: date(time.February, 15), CategoryID: "food", AccountID: "checking", Amount: money.New(-514, "USD")})

	s := open(t, app, api, "/budgets?month=2026-02&cover=food")
	s.WaitFor("initial offer", has(s, "gives $43.14"))
	enter(s, "Amount", "0")
	s.WaitFor("cleared gives text", func() bool { return !strings.Contains(s.Text(), "gives $") })
	enter(s, "Amount", "-5")
	time.Sleep(150 * time.Millisecond)
	if strings.Contains(s.Text(), "gives $") {
		t.Errorf("zero/negative amount still showed stale gives text: %s", s.Text())
	}
}
