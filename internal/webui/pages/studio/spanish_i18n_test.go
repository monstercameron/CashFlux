// SPDX-License-Identifier: MIT

//go:build !js

package studio

import (
	"context"
	"strings"
	"testing"

	"github.com/monstercameron/GoWebFrameWerks/app"
	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/router"
	"github.com/monstercameron/GoWebFrameWerks/rx"
	"github.com/monstercameron/GoWebFrameWerks/testkit"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/studio"
	"github.com/monstercameron/CashFlux/internal/kernel/workflows"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/webui/design"
	"github.com/monstercameron/CashFlux/internal/webui/language"
)

func withSpanishStudioCtx(t *testing.T, fn func(context.Context)) {
	t.Helper()
	texts, err := language.Read("es")
	if err != nil {
		t.Fatal(err)
	}
	mux := router.New()
	mux.Handle("/t", func(ctx context.Context, _ *router.Context) h.Node {
		fn(ctx)
		return h.Fragment()
	})
	ui := app.New(mux, app.WithSetup(func(c context.Context) context.Context {
		bundle := i18n.NewBundle("es")
		bundle.AddCatalog("es", i18n.Catalog{Messages: texts.Messages})
		c = i18n.WithLocale(i18n.WithBundle(c, bundle), "es")
		return design.Provide(c, &design.Runtime{
			Commits: rx.New(uint64(0)),
			Notices: func(notices []kernel.Notice) string {
				if len(notices) == 0 {
					return ""
				}
				if got := texts.Kernel[notices[0].Code]; got != "" {
					return got
				}
				return notices[0].Code
			},
		})
	}))
	env := testkit.New(t, testkit.WithApp(ui))
	env.HydrateSSR("/t")
	env.Flush()
}

func TestSpanishFigureSearchAndSort(t *testing.T) {
	withSpanishStudioCtx(t, func(ctx context.Context) {
		groups := []studio.FigureGroup{{
			Subject: studio.Money,
			Figures: []studio.FigureRow{
				{Name: "safe_to_spend", Title: studio.Label{Code: "studio.figure.safe_to_spend"}},
				{Name: "net_worth", Title: studio.Label{Code: "studio.figure.net_worth"}},
				{Name: "income", Title: studio.Label{Code: "studio.figure.income"}},
			},
		}}
		for _, tc := range []struct {
			query string
			want  string
		}{
			{"patrimonio", "net_worth"},
			{"ingresos", "income"},
			{"gastar", "safe_to_spend"},
		} {
			got := filterFigureGroups(ctx, groups, tc.query)
			if len(got) != 1 || len(got[0].Figures) != 1 || got[0].Figures[0].Name != tc.want {
				t.Errorf("filterFigureGroups(%q) = %+v, want [%s]", tc.query, got, tc.want)
			}
		}
		sorted := filterFigureGroups(ctx, groups, "")
		if len(sorted) != 1 || len(sorted[0].Figures) != 3 {
			t.Fatalf("expected 3 sorted figures, got %+v", sorted)
		}
		titles := []string{
			foldSearch(labelText(ctx, sorted[0].Figures[0].Title)),
			foldSearch(labelText(ctx, sorted[0].Figures[1].Title)),
			foldSearch(labelText(ctx, sorted[0].Figures[2].Title)),
		}
		if titles[0] > titles[1] || titles[1] > titles[2] {
			t.Errorf("Spanish figure titles not sorted: %v", titles)
		}
	})
}

func TestSpanishReadyBelowCaptions(t *testing.T) {
	withSpanishStudioCtx(t, func(ctx context.Context) {
		if got := readyBelow(ctx, "daily"); got != "al día hasta final de mes" {
			t.Errorf("readyBelow(daily) = %q", got)
		}
		income := studio.Value{Kind: studio.Amount, Money: money.New(500000, "USD")}
		words := localizeBelowWords(readyBelow(ctx, "kept"), []studio.Words{
			{Text: "of "},
			{Value: &income},
		})
		if len(words) != 2 || words[0].Text != "de " || words[1].Value == nil || words[1].Value.Money != income.Money {
			t.Errorf("localizeBelowWords(kept) = %+v", words)
		}
		for _, id := range []string{"share", "debt"} {
			if got := readyBelow(ctx, id); !strings.HasPrefix(got, "de ") {
				t.Errorf("readyBelow(%s) = %q, want Spanish 'de ' prefix", id, got)
			}
		}
	})
}

func TestSpanishPresetActionsLocalized(t *testing.T) {
	withSpanishStudioCtx(t, func(ctx context.Context) {
		for id, keys := range presetActionKeys {
			actions := make([]workflows.Action, len(keys))
			got := localizePresetActions(ctx, id, actions)
			for i, k := range keys {
				if k.title != "" && (got[i].Title == "" || got[i].Title == k.title) {
					t.Errorf("%s[%d].Title not localized: %q", id, i, got[i].Title)
				}
				if k.notes != "" && (got[i].Notes == "" || got[i].Notes == k.notes) {
					t.Errorf("%s[%d].Notes not localized: %q", id, i, got[i].Notes)
				}
				if k.message != "" && (got[i].Text == "" || got[i].Text == k.message) {
					t.Errorf("%s[%d].Text not localized: %q", id, i, got[i].Text)
				}
			}
		}
	})
}

type captureTryFlows struct {
	workflows.API
	tried []workflows.Draft
}

func (c *captureTryFlows) Form(_ context.Context, seed workflows.Seed) (workflows.Form, error) {
	return workflows.Form{
		Ready: []string{"overdue-bill-task"},
		Draft: workflows.Draft{
			Actions: []workflows.Action{{Kind: workflows.ActionCreateTask, Title: "English title", Notes: "English notes"}},
		},
	}, nil
}

func (c *captureTryFlows) Try(_ context.Context, draft workflows.Draft) (workflows.Run, error) {
	c.tried = append(c.tried, draft)
	return workflows.Run{Matched: true}, nil
}

func TestSpanishTryReadyLocalizesPresetActions(t *testing.T) {
	fake := &captureTryFlows{}
	p := &page{Areas: Areas{Workflows: fake}}
	withSpanishStudioCtx(t, func(ctx context.Context) {
		if _, err := p.tryReady(ctx, "overdue-bill-task", "Recordarme una factura"); err != nil {
			t.Fatalf("tryReady: %v", err)
		}
	})
	if len(fake.tried) == 0 || len(fake.tried[len(fake.tried)-1].Actions) != 1 {
		t.Fatalf("expected tried draft with 1 action, got %+v", fake.tried)
	}
	got := fake.tried[len(fake.tried)-1].Actions[0]
	if got.Title == "" || got.Title == "English title" || strings.Contains(got.Title, "wfpreset.") {
		t.Errorf("tryReady action Title not localized to Spanish: %q", got.Title)
	}
	if got.Notes == "" || got.Notes == "English notes" || strings.Contains(got.Notes, "wfpreset.") {
		t.Errorf("tryReady action Notes not localized to Spanish: %q", got.Notes)
	}
}

func TestNoValueProblemRendersCleanInEnglishAndSpanish(t *testing.T) {
	texts, err := language.Read("es")
	if err != nil {
		t.Fatal(err)
	}
	prob := &kernel.Problem{Field: "formula", Code: studio.ProblemNoValue}
	withSpanishStudioCtx(t, func(ctx context.Context) {
		got := problemText(ctx, prob)
		if got != texts.Kernel[studio.ProblemNoValue] || strings.Contains(got, "%!(EXTRA") {
			t.Errorf("ES problemText(noValue) = %q", got)
		}
	})
	if strings.Contains(texts.Kernel[studio.ProblemNoValue], "%") {
		t.Errorf("ES studio.problem.noValue has unexpected format verb: %q", texts.Kernel[studio.ProblemNoValue])
	}
}
