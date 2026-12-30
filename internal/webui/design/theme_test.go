// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package design_test

import (
	"context"
	"regexp"
	"slices"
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

// The rule for the head of a panel holds on to what the widget draws, so a new version of the widget
// must not slip out from under it.
func TestButtonsOfAPanelGoBelowItsTitle(t *testing.T) {
	mux := router.New()
	mux.Handle("/t", func(ctx context.Context, _ *router.Context) h.Node {
		return widgets.Panel(ctx, widgets.PanelOpts{
			Title: kit.Lit("Each month"), HeadingLevel: 2, HeaderActions: []widgets.Action{{ID: "all", Label: kit.Lit("All bills")}},
			Body: func(ctx context.Context) h.Node {
				return widgets.Panel(ctx, widgets.PanelOpts{Title: kit.Lit("Milestones"), HeadingLevel: 3, Collapsible: true, Open: rx.New(false)})
			},
		})
	})
	page := testkit.RenderSSR(t, app.New(mux, app.WithGlobalCSS(design.GlobalCSS(design.Theme())...)), "/t")
	if !regexp.MustCompile(`<div[^>]* data-open="false"[^>]*><h3[^>]*>.*?<button.*? id="[^"]*-title"[^>]*>(<!--[^>]*-->)?Milestones<`).MatchString(page.HTML) {
		t.Errorf("the title of a panel that folds is not in the button of its head: %s", page.HTML)
	}
	if !regexp.MustCompile(`<div[^>]* data-open="true"[^>]*><h2.*? id="[^"]*-title"[^>]*>(<!--[^>]*-->)?Each month<`).MatchString(page.HTML) {
		t.Errorf("the title is not the first thing in the head of the panel: %s", page.HTML)
	}
	css := strings.ReplaceAll(page.CSS, " ", "")
	for _, rule := range []string{"{flex-basis:min-content", `[id$="-title"]{font-size:min(var(--fw-text-lg),9vw)`, `button[id$="-title"]{font-size:min(var(--fw-text-lg),7.5vw)`} {
		if !strings.Contains(css, "[data-open]>:is(h2,h3,h4,h5,h6):first-child"+rule) {
			t.Errorf("no rule %s keeps the words of the title whole", rule)
		}
	}
}

// TestHighContrastAmberAndTrack pins budgets-1 look F10 and budgets-2 look F10: in High Contrast,
// --fw-chart-1 is emerald (distinct from --fw-chart-3 amber), the unfilled bar track contrasts with
// white --fw-fg marks, drawer meters avoid white fills, and FullMatrix current-month cells stay on
// a dark surface so red over labels keep >= 4.5:1 contrast. Light and dark stay untouched.
func TestHighContrastAmberAndTrack(t *testing.T) {
	theme := design.Theme()
	var chart1, chart3, track string
	for _, tok := range theme.Tokens {
		switch tok.Name {
		case "--fw-chart-1":
			chart1 = tok.Contrast
			if tok.Light != "#126840" || tok.Dark != "#7EDBA6" {
				t.Errorf("--fw-chart-1 Light/Dark changed: %q / %q", tok.Light, tok.Dark)
			}
		case "--fw-chart-3":
			chart3 = tok.Contrast
		}
	}
	for _, tok := range theme.Extra {
		if tok.Name == "--cf-track" {
			track = tok.Contrast
			if tok.Light != "var(--fw-border)" || tok.Dark != "var(--fw-border)" {
				t.Errorf("--cf-track = %q and %q in light and dark, want the border colour", tok.Light, tok.Dark)
			}
		}
	}
	if chart1 != "var(--fw-emerald)" {
		t.Errorf("--fw-chart-1 Contrast = %q, want var(--fw-emerald)", chart1)
	}
	if chart3 != "var(--fw-amber)" {
		t.Errorf("--fw-chart-3 Contrast = %q, want var(--fw-amber)", chart3)
	}
	if track == "" || track == "#FFFFFF" || track == "var(--fw-border)" || track == "var(--fw-fg)" {
		t.Errorf("--cf-track Contrast = %q, want a dark contrasting track colour", track)
	}
	page := testkit.RenderSSR(t, app.New(router.New(), app.WithGlobalCSS(design.GlobalCSS(theme)...)), "/")
	css := strings.ReplaceAll(page.CSS, " ", "")
	for _, want := range []string{
		`[data-theme="contrast"]#modal-root[role="meter"]{--c-area:var(--fw-blue)`,
		`[data-theme="contrast"][data-matrix="full"]:is([role="columnheader"],[role="gridcell"])[data-current="true"]{background:var(--fw-surface)`,
	} {
		if !strings.Contains(css, want) {
			t.Errorf("missing High Contrast rule %s", want)
		}
	}
}

// The browser scrolls to what gets the focus, and knows of the header only by this rule. Without it a
// field above the window ends up under the header. tools/webpreview/pages/keyboard.mjs looks at the pages.
func TestThePageKeepsRoomForItsHeader(t *testing.T) {
	mux := router.New()
	mux.Handle("/t", func(ctx context.Context, _ *router.Context) h.Node {
		return widgets.NavBar(ctx, widgets.NavBarOpts{Brand: kit.Lit("CashFlux"), Sticky: true})
	})
	page := testkit.RenderSSR(t, app.New(mux, app.WithGlobalCSS(design.GlobalCSS(design.Theme())...)), "/t")
	css := strings.ReplaceAll(page.CSS, " ", "")
	for _, rule := range []string{
		":root{scroll-padding-top:calc(var(--bar-height,var(--fw-size-bar))+var(--fw-space-sm))",
		`header[data-sticky="true"]:is(a,button){scroll-margin-top:calc(-1*calc(var(--bar-height,var(--fw-size-bar))+var(--fw-space-sm)))`,
		`[role="tablist"]:not([data-overflow="wrap"],[aria-orientation="vertical"])>[role="tab"][aria-selected="true"]{scroll-initial-target:nearest`,
	} {
		if !strings.Contains(css, rule) {
			t.Errorf("no rule %s", rule)
		}
	}
	if !regexp.MustCompile(`<header[^>]* data-sticky="true"`).MatchString(page.HTML) {
		t.Errorf("the header does not say that it stays in sight: %s", page.HTML)
	}
}

// The menu beside the page stops below the measured header and keeps room for its sticky search bar
// and footer, so Tab and Shift+Tab do not hide menu links behind them (#772).
func TestTheSideMenuKeepsRoomForHeaderAndItsBars(t *testing.T) {
	mux := router.New()
	mux.Handle("/t", func(ctx context.Context, _ *router.Context) h.Node {
		return design.PageMenu(ctx, design.PageMenuOpts{
			Label: kit.Lit("Pages"), Column: true, Arrange: func() {},
			Groups: rx.Const([]design.MenuGroup{{ID: "g", Label: kit.Lit("Group"), Items: []design.MenuItem{
				{NavItem: widgets.NavItem{ID: "home", Label: kit.Lit("Home"), Href: "/", Leading: design.IconHome.Draw}},
			}}}),
		})
	})
	page := testkit.RenderSSR(t, app.New(mux, app.WithGlobalCSS(design.GlobalCSS(design.Theme())...)), "/t")
	css := strings.ReplaceAll(page.CSS, " ", "")
	for _, want := range []string{
		"top:var(--bar-height,var(--fw-size-bar))",
		"height:calc(var(--fw-size-viewport)-var(--bar-height,var(--fw-size-bar)))",
		"scroll-padding-top:var(--menu-top-room,0px)",
		"scroll-padding-bottom:var(--menu-foot-room,0px)",
	} {
		if !strings.Contains(css, want) {
			t.Errorf("side menu CSS missing %s", want)
		}
	}
	for _, want := range []string{"--menu-top-room:", "--menu-foot-room:"} {
		if !strings.Contains(page.HTML, want) {
			t.Errorf("side menu HTML missing inline room prop %s", want)
		}
	}
}

// The search above a menu and the commands below it cover the margin of a drawer too. Half a line of the list
// stood below "Customize".
func TestNothingShowsBesideTheFixedPartsOfAMenu(t *testing.T) {
	mux := router.New()
	mux.Handle("/t", func(ctx context.Context, _ *router.Context) h.Node {
		return design.PageMenu(ctx, design.PageMenuOpts{Label: kit.Lit("Pages"), Arrange: func() {}, Groups: rx.Const([]design.MenuGroup(nil))})
	})
	css := strings.ReplaceAll(testkit.RenderSSR(t, app.New(mux), "/t").CSS, " ", "")
	for _, want := range []string{
		"--menu-spill:var(--fw-space-sm)",
		"box-shadow:0calc(-1*var(--menu-spill,0px))0var(--menu-ground,transparent)",
		"box-shadow:0var(--menu-spill,0px)0var(--menu-ground,transparent)",
	} {
		if !strings.Contains(css, want) {
			t.Errorf("missing %s", want)
		}
	}
}

// The toast alignment rules hold on to the structure widgets.Toaster draws and align the icon,
// first line of text, action button and close button on one vertical centre line.
func TestMessagesAlignTheirContents(t *testing.T) {
	s := draw(t, webuitest.New(t), func(ctx context.Context) h.Node {
		toaster := widgets.NewToaster(ctx, widgets.ToasterOpts{})
		toaster.Show(widgets.Toast{ID: "plain", Text: kit.Lit("Undone"), Duration: -1})
		toaster.Show(widgets.Toast{ID: "titled", Title: kit.Lit("Saved"), Text: kit.Lit("Two lines"), ActionLabel: kit.Lit("Undo"), Duration: -1})
		return toaster.Node(ctx)
	})
	for selector, want := range map[string][]string{
		"[data-toast-width] [data-tone] > span[aria-hidden]":   {"i", "i"},
		"[data-toast-width] [data-tone] > div > div":           {"Undone", "SavedTwo lines"},
		"[data-toast-width] [data-tone] > div > div > strong":  {"Saved"},
		"[data-toast-width] [data-tone] > div > span > button": {"Undo"},
		"[data-toast-width] [data-tone] > span > button":       {"\u00d7", "\u00d7"},
	} {
		var got []string
		for _, element := range s.QueryAll(selector) {
			got = append(got, element.Text())
		}
		if !slices.Equal(got, want) {
			t.Errorf("%s: got %q, want %q", selector, got, want)
		}
	}
	page := testkit.RenderSSR(t, app.New(router.New(), app.WithGlobalCSS(design.GlobalCSS(design.Theme())...)), "/")
	css := strings.ReplaceAll(page.CSS, " ", "")
	for _, want := range []string{
		"[data-toast-width][data-tone]{--toast-row:var(--fw-control-icon-sm)",
		"[data-toast-width][data-tone]{--toast-row:var(--fw-touch-target)",
		"[data-toast-width][data-tone]>span:first-child{margin-block-start:calc((var(--toast-row)-var(--fw-text-xl))/2)",
		"--toast-line:var(--fw-text-md)",
		":first-child:has(>strong){--toast-line:var(--fw-text-base)",
		"padding-block:max(0px,calc((var(--toast-row)-var(--toast-line)*var(--fw-leading-normal))/2))",
		"flex-wrap:wrap;align-items:center;gap:var(--fw-space-2xs);padding:var(--fw-space-xs)",
		"order:1;margin-block-start:0",
		"display:contents",
		"order:0;flex-basis:100%;padding-block:0",
		":is([data-toast-width][data-tone]>span+div>span){order:2}",
		":is([data-toast-width][data-tone]>span+div+span){order:3;margin-inline-start:auto}",
	} {
		if !strings.Contains(css, want) {
			t.Errorf("missing toast alignment rule %s", want)
		}
	}
}

// A checkable non-radio menu entry shows its sign when unchecked and keeps its checkmark when on.
func TestCheckedMenuEntryShowsSignOnlyWhenOff(t *testing.T) {
	check := func(on bool, wantSVG bool, wantCheck string) {
		t.Helper()
		s := draw(t, webuitest.New(t), func(ctx context.Context) h.Node {
			return design.Menu(ctx, widgets.MenuOpts{
				Label: kit.Lit("More"),
				Items: []widgets.MenuEntry{
					{ID: "leave", Label: kit.Lit("Leave out of reports"), Checked: rx.Const(on)},
					{ID: "delete", Label: kit.Lit("Delete")},
				},
			})
		})
		s.Press("button", "More")
		items := s.QueryAll("[role=menuitem], [role=menuitemcheckbox]")
		if len(items) != 2 {
			t.Fatalf("got %d menu items, want 2", len(items))
		}
		if gotSVG := len(s.QueryAll(`[data-sign="hidden"]`)) > 0; gotSVG != wantSVG {
			t.Errorf("on=%t: data-sign=hidden present=%t, want %t", on, gotSVG, wantSVG)
		}
		if gotCheck, _ := items[0].Attr("aria-checked"); gotCheck != wantCheck {
			t.Errorf("on=%t: aria-checked=%q, want %q", on, gotCheck, wantCheck)
		}
		if on && !strings.Contains(items[0].Text(), "\u2713") {
			t.Errorf("on=true: checkmark missing from %q", items[0].Text())
		}
	}
	check(false, true, "false")
	check(true, false, "true")
}
