// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package custom_test

import (
	"context"
	"strings"
	"testing"

	"github.com/monstercameron/CashFlux/internal/kernel/pages"
	"github.com/monstercameron/CashFlux/internal/money"
	page "github.com/monstercameron/CashFlux/internal/webui/pages/custom"
)

func TestArrangeButtonOnPopulatedEditablePage(t *testing.T) {
	s := open(t, page.Example(), "/p/side-hustle")
	s.WaitFor("the arrange button", func() bool { return len(s.QueryAll("header button")) >= 1 && s.Find("button", "Arrange tiles") != nil })
	s.Press("button", "Arrange tiles")
	s.WaitFor("the arranger drawer", has(s, "On this page"))

	s = open(t, changed{page.Example(), viewer}, "/p/side-hustle")
	s.WaitFor("the viewer note", has(s, "You can look at this page, but not change it."))
	if strings.Contains(s.Text(), "Arrange tiles") {
		t.Error("viewer sees Arrange tiles button")
	}

	s = open(t, page.Example(), "/p/new")
	s.WaitFor("the empty board", has(s, "There are no tiles on this page"))
	for _, btn := range s.QueryAll("header button") {
		if strings.Contains(btn.Text(), "Arrange tiles") {
			t.Errorf("empty page shows header button %q", btn.Text())
		}
	}
}

func TestArrangeBuildTileLinksToCurrentPage(t *testing.T) {
	for _, tc := range []struct {
		slug, wantHref string
	}{
		{"side-hustle", "/studio?open=new&on=side"},
		{"trip", "/studio?open=new&on=trip"},
	} {
		t.Run(tc.slug, func(t *testing.T) {
			s := open(t, page.Example(), "/p/"+tc.slug+"?open=tiles")
			s.WaitFor("the arranger drawer", has(s, "On this page"))
			links := s.QueryAll(`a[href="` + tc.wantHref + `"]`)
			if len(links) != 1 {
				t.Fatalf("got %d links to %q, want 1", len(links), tc.wantHref)
			}
			if !strings.Contains(links[0].Text(), "Build a tile") {
				t.Errorf("build link text = %q, want Build a tile", links[0].Text())
			}
		})
	}
}

type previewOverride struct {
	pages.API
	opening pages.Opening
}

func (p previewOverride) PreviewOpening(context.Context, string) (pages.Opening, error) {
	return p.opening, nil
}

func TestSettingsLiveOpeningPreview(t *testing.T) {
	app, api := household(t)
	s := openOn(t, app, api, "/p/shop?open=settings")
	s.WaitFor("the settings form", func() bool { return s.Field("Sentence at the top") != nil })

	s.Fill("Sentence at the top", "Income is {{income}} this month.")
	s.WaitFor("the live preview", has(s, "Preview: Income is $0 this month."))

	s.Fill("Sentence at the top", "Check {{does_not_exist}}")
	s.WaitFor("the gone warning", has(s, "The sentence at the top uses a figure that is gone."))

	s.Fill("Sentence at the top", "{{income / (accounts - accounts)}}")
	s.WaitFor("the failed warning", has(s, "The sentence at the top cannot be worked out."))

	s.Fill("Sentence at the top", "")
	s.WaitFor("the preview to clear", func() bool {
		return !strings.Contains(s.Text(), "cannot be worked out") && !strings.Contains(s.Text(), "Preview:")
	})

	missingAPI := previewOverride{
		API: api,
		opening: pages.Opening{
			State:   pages.Ready,
			Missing: []string{"EUR"},
			Words: []pages.Words{
				{Text: "Total "},
				{Value: &pages.Value{Kind: pages.Amount, Money: money.New(10000, "USD")}},
			},
		},
	}
	s = openOn(t, app, missingAPI, "/p/shop?open=settings")
	s.WaitFor("the settings form", func() bool { return s.Field("Sentence at the top") != nil })
	s.Fill("Sentence at the top", "Total {{income}}")
	s.WaitFor("the preview with amount", has(s, "Preview: Total $100"))
	s.WaitFor("the missing currency warning", has(s, "That leaves out amounts in EUR, which have no exchange rate."))
}

func TestExamplePreviewOpeningStub(t *testing.T) {
	api := page.Example()
	empty, err := api.PreviewOpening(t.Context(), "   ")
	if err != nil || empty.State != pages.NoOpening {
		t.Fatalf("empty PreviewOpening = (%+v, %v), want NoOpening", empty, err)
	}
	ready, err := api.PreviewOpening(t.Context(), "  Hello world  ")
	if err != nil || ready.State != pages.Ready || len(ready.Words) != 1 || ready.Words[0].Text != "Hello world" {
		t.Fatalf("text PreviewOpening = (%+v, %v), want Ready Hello world", ready, err)
	}
}

func TestDamagedTileSuppressesChangeKeepsTakeOff(t *testing.T) {
	with := func(p *pages.Page) error {
		for i := range p.Tiles {
			if p.Tiles[i].ID == "note" {
				p.Tiles[i].Damaged = true
				p.Tiles[i].Elsewhere = true
			}
		}
		return nil
	}
	s := open(t, changed{page.Example(), with}, "/p/garden?open=tiles")
	s.Press("button", "More for What we agreed")
	s.WaitFor("Take off menuitem", func() bool { return s.Find("menuitem", "Take off") != nil })
	for _, item := range s.QueryAll(`[role="menuitem"]`) {
		if strings.Contains(item.Text(), "Change") {
			t.Errorf("damaged tile should not offer %q", item.Text())
		}
	}
	s.Press("menuitem", "Take off")
	s.WaitFor("the empty board", func() bool { return order(s) == "" })
}
