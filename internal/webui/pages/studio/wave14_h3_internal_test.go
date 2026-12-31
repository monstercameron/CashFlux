// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package studio

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/app"
	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/router"
	"github.com/monstercameron/GoWebFrameWerks/rx"
	"github.com/monstercameron/GoWebFrameWerks/testkit"

	"github.com/monstercameron/CashFlux/internal/kernel/studio"
	"github.com/monstercameron/CashFlux/internal/kernel/workflows"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

func withEnglishStudio(t *testing.T, view func(context.Context) h.Node) *testkit.TestDOM {
	t.Helper()
	mux := router.New()
	mux.Handle("/t", func(c context.Context, _ *router.Context) h.Node {
		return view(c)
	})
	ui := app.New(mux, app.WithSetup(func(c context.Context) context.Context {
		bundle := i18n.NewBundle("en")
		bundle.AddCatalog("en", Copy)
		c = i18n.WithBundle(c, bundle)
		return design.Provide(c, &design.Runtime{Commits: rx.New(uint64(0))})
	}))
	env := testkit.New(t, testkit.WithApp(ui))
	dom := env.HydrateSSR("/t")
	env.Flush()
	return dom
}

func TestEmptyChartWithMissingFXSurfacesCurrencies(t *testing.T) {
	shown := studio.Shown{Empty: true, Missing: []string{"CHF"}}
	var gotTitle, gotText string
	dom := withEnglishStudio(t, func(ctx context.Context) h.Node {
		opts := emptyText(ctx, shown, false)
		if opts != nil {
			gotTitle = opts.Title.Resolve(ctx)
			gotText = opts.Text.Resolve(ctx)
		}
		p := &page{}
		return p.small(ctx, rx.Const(shown), rx.Const("k"))
	})
	if !strings.Contains(gotTitle, "Nothing to show yet") {
		t.Errorf("emptyText title = %q, want Nothing to show yet", gotTitle)
	}
	if !strings.Contains(gotText, "CHF") {
		t.Errorf("emptyText text = %q, want CHF missing currency note", gotText)
	}
	if !strings.Contains(dom.Text(), "CHF") {
		t.Errorf("wall small empty chart text = %q, want CHF", dom.Text())
	}
}

func TestStepResultTextSurfacesMissingFX(t *testing.T) {
	val := studio.Value{Kind: studio.Amount, Money: money.New(184050, "USD")}
	var gotVal, gotRows string
	withEnglishStudio(t, func(ctx context.Context) h.Node {
		gotVal = resultText(ctx, studio.StepShown{ID: "n1", Rows: -1, Value: &val, Missing: []string{"CHF"}})
		gotRows = resultText(ctx, studio.StepShown{ID: "n2", Rows: 3, Missing: []string{"CHF"}})
		return h.Fragment()
	})
	if !strings.Contains(gotVal, "without CHF") {
		t.Errorf("step value result = %q, want missing CHF qualifier", gotVal)
	}
	if !strings.Contains(gotRows, "CHF") {
		t.Errorf("step rows result = %q, want missing CHF qualifier", gotRows)
	}
}

func TestReadyFlowTitleIsHonest(t *testing.T) {
	var got string
	withEnglishStudio(t, func(ctx context.Context) h.Node {
		got = readyTitle(ctx, "flow")
		return h.Fragment()
	})
	if got != "Money in and out by month" {
		t.Errorf("readyTitle(flow) = %q, want %q", got, "Money in and out by month")
	}
}

func TestJoinedStepsRenderChildTitleAndSentence(t *testing.T) {
	inc := studio.Shown{
		Title: "Income", Kind: studio.Figure,
		Lines: []studio.LineShown{{Value: studio.Value{Kind: studio.Amount, Money: money.New(624000, "USD")}}},
	}
	exp := studio.Shown{
		Title: "Spending", Kind: studio.Figure,
		Lines: []studio.LineShown{{Value: studio.Value{Kind: studio.Amount, Money: money.New(461238, "USD")}}},
	}
	joined := studio.Shown{Title: "Summary", Kind: studio.Steps, Parts: []studio.Shown{inc, exp}}
	dom := withEnglishStudio(t, func(ctx context.Context) h.Node {
		return source{}.still(ctx, joined).panel(ctx, 2)
	})
	text := dom.Text()
	for _, want := range []string{"Income", "$6,240", "Spending", "$4,612.38"} {
		if !strings.Contains(text, want) {
			t.Errorf("joined steps output missing %q: %q", want, text)
		}
	}
}

func TestAlsoTextHandlesPlacesWithoutDuplication(t *testing.T) {
	places := []studio.Place{
		{ID: studio.HomeID},
		{ID: "trip", Name: "Portugal"},
		{ID: "car", Name: "Car"},
	}
	var got string
	withEnglishStudio(t, func(ctx context.Context) h.Node {
		got = alsoText(ctx, places)
		return h.Fragment()
	})
	if got != "Also on Portugal and Car" {
		t.Errorf("alsoText = %q, want %q", got, "Also on Portugal and Car")
	}
}

func TestDeletedWorkflowHistoryShowsDeletedLabelWithoutBrokenLink(t *testing.T) {
	runs := workflows.Runs{
		Today: time.Date(2026, time.December, 30, 0, 0, 0, 0, time.UTC),
		Runs: []workflows.Run{{
			ID: "r1", WorkflowID: "gone-wf", Deleted: true,
			Day: time.Date(2026, time.December, 29, 0, 0, 0, 0, time.UTC), Matched: true, Done: 1,
		}},
	}
	dom := withEnglishStudio(t, func(ctx context.Context) h.Node {
		p := &page{}
		return p.history(ctx, rx.Const(runs), func() {})
	})
	if !strings.Contains(dom.Text(), "Deleted workflow") {
		t.Errorf("deleted workflow run text = %q, want Deleted workflow", dom.Text())
	}
	if links := dom.QueryAll(`a[href*="gone-wf"]`); len(links) != 0 {
		t.Errorf("deleted workflow run rendered broken link to gone-wf: %d", len(links))
	}
}
