// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package design_test

import (
	"context"
	"strconv"
	"strings"
	"testing"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// More than usual is no error: nothing about it is red, and it does not read like a budget.
func TestBarsAgainstTheUsualAmount(t *testing.T) {
	bar := design.PaceBar{ID: "out", Name: "Eating out", Says: "$120.40 more than usual", Spent: money.New(29220, "USD"), Limit: money.New(17180, "USD"), Compare: true}
	s := showpiece(t, design.ShowpieceOpts{Picture: design.PacePicture(rx.Const([]design.PaceBar{bar}))})
	if text := s.Text(); !strings.Contains(text, "$292.20, usually $171.80") || strings.Contains(text, "of $171.80") {
		t.Errorf("it reads %q", text)
	}
	if red, ink := len(s.QueryAll(`[data-over="true"]`)), len(s.QueryAll(`[data-over="usual"]`)); red != 0 || ink != 1 {
		t.Errorf("%d bars are red and %d are ink", red, ink)
	}
}

// The limits of all bars stand under each other, however long the words behind a bar are: every bar shares
// the columns of the picture.
func TestAllBarsShareTheirColumns(t *testing.T) {
	bars := []design.PaceBar{
		{ID: "shopping", Name: "Shopping", Says: "$2,314.50 more than usual", Spent: money.New(256500, "USD"), Limit: money.New(25050, "USD"), Elapsed: 71},
		{ID: "travel", Name: "Travel", Says: "$210 less", Limit: money.New(21000, "USD"), Elapsed: 71},
	}
	rules := rulesOf(t, func(ctx context.Context) h.Node {
		return design.Showpiece(ctx, design.ShowpieceOpts{ID: "bars", Picture: design.PacePicture(rx.Const(bars))})
	})
	for what, element := range map[string]string{"the list": `<ol[^>]*role="list"[^>]*>`, "a bar": `<li[^>]*data-bar="travel"[^>]*>`, "its row": `<div[^>]*data-whole="false"[^>]*>`} {
		if got := rules(element, "@container (min-width: 44rem)"); !strings.Contains(got, "grid-template-columns:subgrid") {
			t.Errorf("%s has columns of its own: %q", what, got)
		}
	}
}

func TestPaceBarShowsSignAndSeparateNotes(t *testing.T) {
	bars := []design.PaceBar{
		{ID: "all", Whole: true, Name: "All budgets", Says: "$100.00 left", Spent: money.New(20000, "USD"), Limit: money.New(30000, "USD")},
		{ID: "food", Name: "Groceries", Sign: "groceries", Says: "$20.00 over", Tone: design.Bad, Note: "Each week\n$100.00, less $20.00 over in November", Spent: money.New(10000, "USD"), Limit: money.New(8000, "USD")},
	}
	s := showpiece(t, design.ShowpieceOpts{
		ID: "budgets", Picture: design.PacePicture(rx.Const(bars)),
		Choose: func(string) {}, ChooseLabel: design.ShowpieceOpts{}.ChooseLabel,
	})
	if len(s.QueryAll(`[data-category-sign="groceries"]`)) != 1 {
		t.Errorf("expected groceries category glyph on bar")
	}
	if len(s.QueryAll(`button[data-whole="false"]`)) != 1 {
		t.Errorf("expected clickable budget bar button")
	}
	if len(s.QueryAll(`button[data-paper-keep]`)) != 1 {
		t.Errorf("expected clickable budget bar button to keep itself in print via data-paper-keep")
	}
	if len(s.QueryAll(`div[data-whole="true"]`)) != 1 || len(s.QueryAll(`button[data-whole="true"]`)) != 0 {
		t.Errorf("All budgets must stay non-clickable")
	}
	if got := s.Text(); !strings.Contains(got, "Each week") || !strings.Contains(got, "$100.00, less $20.00 over in November") {
		t.Errorf("missing separate note lines in %q", got)
	}
	if got := s.Text(); !strings.Contains(got, "$80.00, Each week, $100.00") {
		t.Errorf("bar accessible text lacks separator between amount and notes: %q", got)
	}
}

func TestPaceTitleScalesAndHyphenatesInSlimList(t *testing.T) {
	bars := []design.PaceBar{{ID: "transport", Name: "Transportation", Says: "$10.00 left", Spent: money.New(1000, "USD"), Limit: money.New(2000, "USD")}}
	rules := rulesOf(t, func(ctx context.Context) h.Node {
		return design.Showpiece(ctx, design.ShowpieceOpts{ID: "budgets", Picture: design.PacePicture(rx.Const(bars))})
	})
	got := rules(`<span[^>]*data-pace-title[^>]*>`, "@container (max-width: 14rem)")
	for _, want := range []string{"hyphens:auto", "hyphenate-limit-chars:1254", "font-size:min(var(--pace-text,var(--fw-text-base)),8cqi)"} {
		if !strings.Contains(got, want) {
			t.Errorf("pace title in slim list has %q, want %q", got, want)
		}
	}
}

// R7-7-5: at 320 px (narrowList, 18rem) a budget bar stacks its name above its reading instead of
// breaking ordinary words like "Transportation" mid-word.
func TestPaceBarStacksAndAvoidsAnywhereWrapInNarrowList(t *testing.T) {
	bars := []design.PaceBar{{ID: "transport", Name: "Transportation", Says: "$1,094.86 left", Spent: money.New(20514, "USD"), Limit: money.New(130000, "USD")}}
	rules := rulesOf(t, func(ctx context.Context) h.Node {
		return design.Showpiece(ctx, design.ShowpieceOpts{ID: "budgets", Picture: design.PacePicture(rx.Const(bars))})
	})
	rowNarrow := rules(`<div[^>]*data-whole="false"[^>]*>`, "@container (max-width: 18rem)")
	if !strings.Contains(rowNarrow, "grid-template-columns:minmax(0,1fr)") {
		t.Errorf("paceRow in narrowList has %q, want single column minmax(0,1fr)", rowNarrow)
	}
	// paceName must use break-word, never overflow-wrap: anywhere.
	nameBase := rules(`<span[^>]*><span[^>]*>(?:<!--[^>]*-->)*<span[^>]*data-pace-title`, "@layer fw-base")
	if strings.Contains(nameBase, "overflow-wrap:anywhere") {
		t.Errorf("paceName must not use overflow-wrap: anywhere, got %q", nameBase)
	}
}

func TestPaceBarCushionShowsForRolloverAndPool(t *testing.T) {
	parsePct := func(t *testing.T, val string) float64 {
		t.Helper()
		num, err := strconv.ParseFloat(strings.TrimSuffix(val, "%"), 64)
		if err != nil || !strings.HasSuffix(val, "%") {
			t.Fatalf("expected percentage CSS var, got %q (err=%v)", val, err)
		}
		return num
	}

	bars := []design.PaceBar{
		{ID: "all", Whole: true, Name: "All budgets", Says: "$150.00 left", Spent: money.New(55000, "USD"), Limit: money.New(70000, "USD"), Base: money.New(60000, "USD"), Elapsed: 50},
		{ID: "groceries", Name: "Groceries", Says: "$50.00 over", Tone: design.Bad, Spent: money.New(55000, "USD"), Limit: money.New(50000, "USD"), Base: money.New(40000, "USD"), Elapsed: 50},
	}
	s := showpiece(t, design.ShowpieceOpts{ID: "budgets", Picture: design.PacePicture(rx.Const(bars))})

	if got := len(s.QueryAll(`[data-cushion="true"]`)); got != 2 {
		t.Errorf("got %d cushion elements, want 2", got)
	}
	if got := len(s.QueryAll(`[data-base-mark="true"]`)); got != 2 {
		t.Errorf("got %d base-mark elements, want 2", got)
	}

	lanes := s.QueryAll(`[data-bar="groceries"] [data-lane]`)
	if len(lanes) != 1 {
		t.Fatalf("got %d lanes for groceries, want 1", len(lanes))
	}
	baseVar, ok := lanes[0].CSSVar("--base")
	if !ok {
		t.Fatalf("missing --base CSS custom property on groceries lane")
	}
	limitVar, ok := lanes[0].CSSVar("--limit")
	if !ok {
		t.Fatalf("missing --limit CSS custom property on groceries lane")
	}
	basePct, limitPct := parsePct(t, baseVar), parsePct(t, limitVar)
	if basePct <= 0 || basePct >= limitPct {
		t.Errorf("--base = %q (%v), --limit = %q (%v); want 0 < base < limit", baseVar, basePct, limitVar, limitPct)
	}
	if ratio := basePct / limitPct; ratio < 0.799 || ratio > 0.801 {
		t.Errorf("--base/--limit = %.4f (%q / %q), want ~0.8000", ratio, baseVar, limitVar)
	}

	// Whole, Elapsed, and Over still render with unchanged accessible table text.
	if got := s.Text(); !strings.Contains(got, "All budgets") || !strings.Contains(got, "$550.00 of $700.00") || !strings.Contains(got, "$550.00 of $500.00") {
		t.Errorf("unexpected pace text: %q", got)
	}
	if got := len(s.QueryAll(`[data-over="true"]`)); got != 2 {
		t.Errorf("got %d over fills, want 2 (one per bar)", got)
	}

	// Verify forced-colors fallback exists on paceCushion.
	rules := rulesOf(t, func(ctx context.Context) h.Node {
		return design.Showpiece(ctx, design.ShowpieceOpts{ID: "budgets", Picture: design.PacePicture(rx.Const(bars))})
	})
	forced := rules(`<span[^>]*data-cushion="true"[^>]*>`, "@media (forced-colors: active)")
	if !strings.Contains(forced, "border-inline-start:var(--fw-border-width)dashedCanvasText") {
		t.Errorf("paceCushion forced-colors rule = %q, want dashed CanvasText border-inline-start", forced)
	}
}

func TestPaceBarOmitsCushionWhenNoExtraRoom(t *testing.T) {
	cases := map[string]design.PaceBar{
		"zero base":        {ID: "z", Name: "Zero", Says: "$100.00 left", Spent: money.New(10000, "USD"), Limit: money.New(50000, "USD")},
		"base equals lim":  {ID: "eq", Name: "Equal", Says: "$100.00 left", Spent: money.New(10000, "USD"), Limit: money.New(50000, "USD"), Base: money.New(50000, "USD")},
		"base above limit": {ID: "gt", Name: "Deficit", Says: "$100.00 left", Spent: money.New(10000, "USD"), Limit: money.New(50000, "USD"), Base: money.New(60000, "USD")},
		"currency diff":    {ID: "fx", Name: "Mixed", Says: "$100.00 left", Spent: money.New(10000, "USD"), Limit: money.New(50000, "USD"), Base: money.New(40000, "EUR")},
	}
	for name, b := range cases {
		t.Run(name, func(t *testing.T) {
			s := showpiece(t, design.ShowpieceOpts{ID: "budgets", Picture: design.PacePicture(rx.Const([]design.PaceBar{b}))})
			if got := len(s.QueryAll(`[data-cushion]`)); got != 0 {
				t.Errorf("got %d cushion elements, want 0", got)
			}
			if got := len(s.QueryAll(`[data-base-mark]`)); got != 0 {
				t.Errorf("got %d base-mark elements, want 0", got)
			}
		})
	}
}
