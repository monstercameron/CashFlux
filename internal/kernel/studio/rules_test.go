// SPDX-License-Identifier: MIT

package studio_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/kernel/studio"
	"github.com/monstercameron/CashFlux/internal/widgetcfg"
)

// FuzzATextNeverRuns shows any note and checks that it stays text: what comes out are words and links,
// and a link opens a web page, a mail or a page of CashFlux and nothing else.
func FuzzATextNeverRuns(f *testing.F) {
	for _, text := range []string{
		"# Plan\n\nWe have {{income}}", "[a](javascript:alert(1))", "[a](JaVaScRiPt:x) [b](data:text/html,x) [c](vbscript:x)", "[a](//evil.example/x)", `[a](/\evil.example)`,
		"<script>alert(1)</script>", "**<img src=x onerror=y>**", "[a](https://example.com/?q=1) [b](mailto:a@example.com) [c](/reports)", "[a]( javascript:x)", "[a](java\nscript:x)",
		"> quote\n>\n- entry\n* other", "***a** b*", "**", "* ", "*{{", "{{\"<b>\"}}", "[**a**](/x)", "**[a](/x)**", "2 * 3 * 4",
	} {
		f.Add(text)
	}
	f.Fuzz(func(t *testing.T, text string) {
		h := household(t)
		shown := h.show(t, note(text))
		if shown.Trouble != nil {
			t.Fatalf("%q cannot be shown: %+v", text, shown.Trouble)
		}
		for _, block := range shown.Text {
			if !slices.Contains([]studio.BlockKind{studio.Paragraph, studio.Heading, studio.Entry, studio.Quote}, block.Kind) {
				t.Errorf("%q has a part of the kind %q", text, block.Kind)
			}
			for _, w := range block.Words {
				page := strings.HasPrefix(w.Link, "/") && !strings.HasPrefix(w.Link, "//") && !strings.HasPrefix(w.Link, `/\`)
				if w.Link != "" && !page && !strings.HasPrefix(w.Link, "https://") && !strings.HasPrefix(w.Link, "http://") && !strings.HasPrefix(w.Link, "mailto:") {
					t.Errorf("%q links to %q", text, w.Link)
				}
			}
		}
	})
}

// FuzzABrokenWidgetStopsNothing puts any widget of an earlier version between two sound ones and
// checks that both still show what they showed without it.
func FuzzABrokenWidgetStopsNothing(f *testing.F) {
	for _, one := range [][4]string{
		{"kpi", "", "", "income +"}, {"kpi", "", "", "gone"}, {"kpi", "", "", "1 / 0"}, {"kpi", "", "", ""}, {"list", "transactions", "tag:gone", ""}, {"list", "nothing", "", ""},
		{"list", "", "tag:", ""}, {"chart", "", "", ""}, {"text", "", "{{gone}} {{", ""}, {"image", "", "", "gone"}, {"table", "", "", "photo"}, {"table", "", "", "raw"},
		{"component", "recent", "", ""}, {"component", "gone", "", ""}, {"clock", "", "", ""}, {"", "", "", ""}, {"kpi", "", "", strings.Repeat("(", 5000)},
	} {
		f.Add(one[0], one[1], one[2], one[3])
	}
	sound := domain.PageWidget{ID: "first", Type: "kpi", Title: "First", Binding: domain.WidgetBinding{Expr: "income"}}
	last := domain.PageWidget{ID: "last", Type: "list", Title: "Last", Binding: domain.WidgetBinding{Source: "accounts"}}
	f.Fuzz(func(t *testing.T, kind, source, filter, expr string) {
		h := household(t)
		broken := domain.PageWidget{ID: "broken", Type: kind, Title: "Broken", Config: widgetcfg.Config{"text": filter, "count": source, "_account": expr}, Binding: domain.WidgetBinding{Source: source, Filter: filter, Expr: expr, ArtifactID: expr}}
		kerneltest.Seed(t, h.Fixture, kernel.CustomPages, domain.CustomPage{ID: "old", Name: "Old", Slug: "old", Widgets: []domain.PageWidget{sound, broken, last}})
		got := map[string]string{}
		for _, row := range h.page(t).Tiles {
			if row.Title != "Broken" {
				got[row.Title] = text(h.saved(t, row.ID))
			}
		}
		if got["First"] != "3000.00" || got["Last"] != "Abroad 40.00; Bank 3700.00; Card -25.00" {
			t.Errorf("beside %s %q %q %q the others show %q and %q", kind, source, filter, expr, got["First"], got["Last"])
		}
	})
}
