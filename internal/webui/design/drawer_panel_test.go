// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package design_test

import (
	"context"
	"strings"
	"testing"

	"github.com/monstercameron/GoWebFrameWerks/app"
	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/router"
	"github.com/monstercameron/GoWebFrameWerks/rx"
	"github.com/monstercameron/GoWebFrameWerks/testkit"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/webui/design"
	"github.com/monstercameron/CashFlux/internal/webui/webuitest"
)

func TestDrawerUsesWideSize(t *testing.T) {
	s := draw(t, webuitest.New(t), func(ctx context.Context) h.Node {
		return design.Drawer(ctx, design.DrawerOpts{
			Key:   rx.Const("one"),
			Close: func() {},
			Title: func(string) kit.Text { return kit.Lit("Details") },
			Body:  func(context.Context, string, func()) h.Node { return h.P(h.T("Hello")) },
		})
	})
	s.WaitFor("the drawer", func() bool { return len(s.QueryAll(`[role="dialog"]`)) == 1 })
	width, _ := s.QueryAll(`[role="dialog"]`)[0].Attr("data-width")
	if width != string(widgets.WidthLg) {
		t.Errorf("drawer data-width = %q, want %q", width, widgets.WidthLg)
	}
}

func TestFactsRendersDLWithGlyphAndLink(t *testing.T) {
	s := draw(t, webuitest.New(t), func(ctx context.Context) h.Node {
		return design.Facts(ctx, []design.FactItem{
			{Term: kit.Lit("Category"), Value: "Groceries", Sign: "groceries"},
			{Term: kit.Lit("Account"), Value: "Checking", Href: "/accounts?open=checking"},
			{Term: kit.Lit("Counts"), Values: []design.FactValue{
				{Text: "Food", Sign: "groceries"},
				{Text: "Dining", Sign: "eating-out"},
				{Text: "trip"},
			}},
		})
	})
	if got := len(s.QueryAll("dl")); got != 1 {
		t.Fatalf("dl count = %d, want 1", got)
	}
	if got := len(s.QueryAll("dl dt")); got != 3 {
		t.Errorf("dt count = %d, want 3", got)
	}
	if got := len(s.QueryAll("dl dd")); got != 3 {
		t.Errorf("dd count = %d, want 3", got)
	}
	if got := len(s.QueryAll(`dl [data-category-sign="groceries"]`)); got != 2 {
		t.Errorf("groceries glyph count = %d, want 2", got)
	}
	if got := len(s.QueryAll(`dl [data-category-sign="eating-out"]`)); got != 1 {
		t.Errorf("eating-out glyph count = %d, want 1", got)
	}
	links := s.QueryAll(`dl dd a`)
	if len(links) != 1 {
		t.Fatalf("dd link count = %d, want 1", len(links))
	}
	if href, _ := links[0].Attr("href"); href != "/accounts?open=checking" {
		t.Errorf("link href = %q, want /accounts?open=checking", href)
	}
}

func TestSectionActionInHeadingLineOnlyWhenSet(t *testing.T) {
	s := draw(t, webuitest.New(t), func(ctx context.Context) h.Node {
		return design.Record(ctx, design.RecordOpts{
			Sections: []design.Section{
				{Title: kit.Lit("Plain section"), Body: func(context.Context) h.Node { return h.P(h.T("A")) }},
				{
					Title:  kit.Lit("This shop"),
					Action: &widgets.Action{ID: "show-all", Label: kit.Lit("Show all 6"), Variant: kit.Ghost, OnClick: func() {}},
					Body:   func(context.Context) h.Node { return h.P(h.T("B")) },
				},
			},
		})
	})
	sections := s.QueryAll("section")
	if len(sections) != 2 {
		t.Fatalf("sections = %d, want 2", len(sections))
	}
	if strings.Contains(sections[0].Text(), "Show all 6") {
		t.Errorf("plain section unexpectedly contains action text: %q", sections[0].Text())
	}
	// Only the section with Action gets a [data-section-head] wrapper holding its heading and button.
	heads := s.QueryAll("section [data-section-head] button")
	if len(heads) != 1 || !strings.Contains(heads[0].Text(), "Show all 6") {
		t.Errorf("section heading action = %v, want Show all 6 in [data-section-head]", heads)
	}
	if got := len(s.QueryAll("section [data-section-head] h3")); got != 1 {
		t.Errorf("section head h3 count = %d, want 1", got)
	}
}

func TestRecordTablePlainHasNoStickyHeadingOrSorting(t *testing.T) {
	mux := router.New()
	mux.Handle("/t", func(ctx context.Context, _ *router.Context) h.Node { return h.Div() })
	page := testkit.RenderSSR(t, app.New(mux, app.WithGlobalCSS(design.GlobalCSS(design.Theme())...)), "/t")
	css := strings.ReplaceAll(page.CSS, " ", "")
	if !strings.Contains(css, `[data-records][data-plain="true"]theadth{position:static`) {
		t.Errorf("GlobalCSS missing non-sticky plain table heading rule")
	}
	if !strings.Contains(css, `[data-records]:not([data-plain="true"])theadth{position:sticky`) {
		t.Errorf("GlobalCSS sticky rule not scoped away from plain tables")
	}

	s := draw(t, webuitest.New(t), func(ctx context.Context) h.Node {
		return design.RecordTable(ctx, design.RecordTableOpts{
			Plain: true,
			Label: kit.Lit("Earlier"),
			Rows:  rx.Const([]design.Row{{ID: "r1", Title: "Dec 15", Facts: []design.Fact{{Text: "Groceries", Sign: "groceries"}}, Reading: "-$38.40"}}),
			Columns: []design.RecordColumn{
				{ID: "day", Title: kit.Lit("Day"), Part: design.NamePart, Sorts: true},
				{ID: "cat", Title: kit.Lit("Category"), Part: design.FactPart, Fact: 0, Sorts: true},
				{ID: "amt", Title: kit.Lit("Amount"), Part: design.FigurePart, Sorts: true},
			},
			OnSort: func(string, bool) {},
		})
	})
	if len(s.QueryAll(`[data-records][data-plain="true"]`)) != 1 {
		t.Fatal("missing data-plain=true on RecordTable")
	}
	if got := len(s.QueryAll("thead th")); got != 3 {
		t.Fatalf("thead th = %d, want 3", got)
	}
	if got := len(s.QueryAll("thead button")); got != 0 {
		t.Errorf("plain table has %d sort buttons, want 0", got)
	}
	if got := len(s.QueryAll(`tbody [data-category-sign="groceries"]`)); got != 1 {
		t.Errorf("plain table groceries glyph count = %d, want 1", got)
	}
}
