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
	"github.com/monstercameron/GoWebFrameWerks/web/observers"

	"github.com/monstercameron/GoWebFrameWidgets/ds"
	"github.com/monstercameron/GoWebFrameWidgets/kit"

	"github.com/monstercameron/CashFlux/internal/webui/design"
	"github.com/monstercameron/CashFlux/internal/webui/webuitest"
)

// settings is a page with an index, in a window whose width a test changes.
type settings struct {
	*webuitest.Screen
	window    *observers.Mocks
	searching *rx.Signal[bool]
	keyboard  *rx.Signal[bool]
	built     *rx.Signal[int]
}

func openSettings(t *testing.T, address string, phone bool) *settings {
	t.Helper()
	p := &settings{window: observers.NewMocks(), searching: rx.New(false), keyboard: rx.New(false), built: rx.New(0)}
	p.window.SetMediaQuery(ds.BelowMD, phone)
	says := func(text string) func(context.Context) h.Node {
		return func(context.Context) h.Node { p.built.Set(p.built.Peek() + 1); return h.P(h.T(text)) }
	}
	p.Screen = webuitest.New(t).Open(t, "/t", address, func(ctx context.Context, rc *router.Context) h.Node {
		return design.Page(observers.WithMocks(ctx, p.window), design.PageOpts{
			Title: kit.Lit("Settings"), Opening: rx.Const(&design.Opening{Answer: []design.Sentence{design.Written(design.Word("", "All is safe."))}}),
			Topics: &design.TopicsOpts{
				Label: kit.Lit("Settings"), Instead: p.searching.Get, Other: says("Nothing found."), Above: func(context.Context) h.Node { return h.P(h.T("Search here.")) },
				At: func(t *rx.Track) string { return map[string]string{"rate": "currencies"}[rc.Query(t, "open")] },
				Groups: []design.TopicGroup{{Topics: []design.Topic{
					{ID: "start", Title: kit.Lit("Start"), Body: says("Begin.")},
				}}, {Title: kit.Lit("How we count"), Topics: []design.Topic{
					{ID: "currencies", Title: kit.Lit("Currencies"), For: kit.Lit("For everyone."), Summary: rx.Const("US dollar"), Tone: rx.Const(design.Watch), Body: says("Rates.")},
				}}, {Title: kit.Lit("Extras"), Topics: []design.Topic{
					{ID: "keys", Title: kit.Lit("Keyboard"), Unlisted: func(t *rx.Track) bool { return !p.keyboard.Get(t) }, Body: says("Keys.")},
				}}},
			},
		})
	}, copyText)
	return p
}

func (p *settings) current() string {
	for _, el := range p.QueryAll("nav a") {
		if now, _ := el.Attr("aria-current"); now == "page" {
			return el.Text()
		}
	}
	return ""
}

func (p *settings) says(t *testing.T, parts ...string) {
	t.Helper()
	for _, part := range parts {
		if missing, found := strings.CutPrefix(part, "no "); found == strings.Contains(p.Text(), missing) {
			t.Errorf("want %q in:\n%s", part, p.Text())
		}
	}
}

func TestTopicsBesideTheIndex(t *testing.T) {
	p := openSettings(t, "/t", false)
	p.says(t, "All is safe.", "Search here.", "Begin.", "no Rates.", "How we count", "no Extras", "no US dollar")
	expect(t, p.current(), "Start")
	expect(t, focused(p.Screen), "")

	p.Press("link", "Currencies needs a look")
	p.WaitFor("the focus on the title of the topic", func() bool { return focused(p.Screen) == "Currencies" })
	p.says(t, "All is safe.", "For everyone.", "Rates.", "no Begin.")
	expect(t, p.current(), "Currencies needs a look")
	expect(t, len(p.QueryAll("h1")), 1)

	p.Press("link", "Currencies needs a look")
	if focused(p.Screen) != "Currencies" {
		t.Error("a press on the open topic leads to its title too")
	}
}

func TestTopicsOnAPhone(t *testing.T) {
	p := openSettings(t, "/t", true)
	p.says(t, "All is safe.", "US dollar", "no Begin.", "no Rates.")
	expect(t, p.current(), "")

	p.Press("link", "Currencies needs a look US dollar")
	p.WaitFor("the topic as the page", func() bool {
		return focused(p.Screen) == "Currencies" && len(p.QueryAll("h1")) == 1 && len(p.QueryAll("nav")) == 0
	})
	expect(t, p.QueryAll("h1")[0].Text(), "Currencies")
	p.says(t, "Rates.", "no All is safe.", "no Search here.")

	p.Press("link", "Back to Settings")
	p.WaitFor("the focus on the entry it came from", func() bool { return strings.HasPrefix(focused(p.Screen), "Currencies") && len(p.QueryAll("nav")) == 1 })
	expect(t, p.QueryAll("h1")[0].Text(), "Settings")
}

func TestTopicByAddress(t *testing.T) {
	for address, want := range map[string]string{"/t?view=keys": "Keys.", "/t?view=nothing": "Begin.", "/t?open=rate": "Rates.", "/t?open=rate&view=start": "Begin."} {
		openSettings(t, address, false).says(t, want)
	}
	openSettings(t, "/t?view=nothing", true).says(t, "no Begin.", "How we count")
}

func TestTopicsWhileSearching(t *testing.T) {
	for _, phone := range []bool{false, true} {
		p := openSettings(t, "/t", phone)
		p.searching.Set(true)
		p.WaitFor("what was found", func() bool { return strings.Contains(p.Text(), "Nothing found.") })
		p.says(t, "Search here.", "no Begin.")
		expect(t, p.current(), "")
		expect(t, len(p.QueryAll("nav")), map[bool]int{false: 1, true: 0}[phone])
		p.searching.Set(false)
		p.WaitFor("the page as it was", func() bool { return !strings.Contains(p.Text(), "Nothing found.") })
		expect(t, focused(p.Screen), "")
	}
}

// Turning a phone must not throw away what somebody typed.
func TestTopicSurvivesAnotherWidth(t *testing.T) {
	p := openSettings(t, "/t?view=currencies", true)
	built := p.built.Peek()
	p.window.SetMediaQuery(ds.BelowMD, false)
	p.WaitFor("the index", func() bool { return len(p.QueryAll("nav")) == 1 })
	expect(t, p.built.Peek(), built)
	expect(t, focused(p.Screen), "")
	p.keyboard.Set(true)
	p.WaitFor("the entry that is listed now", func() bool { return strings.Contains(p.Text(), "Keyboard") })
}

func TestTopicsPrintUsesFullWidth(t *testing.T) {
	mux := router.New()
	mux.Handle("/t", func(ctx context.Context, _ *router.Context) h.Node {
		return design.Page(ctx, design.PageOpts{
			Title: kit.Lit("Settings"),
			Topics: &design.TopicsOpts{
				Label: kit.Lit("Settings"),
				Groups: []design.TopicGroup{{Topics: []design.Topic{
					{ID: "start", Title: kit.Lit("Start"), Body: func(context.Context) h.Node { return h.P(h.T("Begin.")) }},
				}}},
			},
		})
	})
	page := testkit.RenderSSR(t, app.New(mux, app.WithGlobalCSS(design.GlobalCSS(design.Theme())...)), "/t")
	css := strings.ReplaceAll(page.CSS, " ", "")
	if !strings.Contains(css, "@mediaprint{") || !strings.Contains(css, "grid-template-columns:minmax(0,1fr)") || !strings.Contains(css, "max-width:none") {
		t.Fatalf("print CSS missing full-width topic overrides:\n%s", page.CSS)
	}
}
