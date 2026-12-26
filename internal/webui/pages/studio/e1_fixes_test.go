// SPDX-License-Identifier: MIT

//go:build !js || !wasm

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
	"github.com/monstercameron/GoWebFrameWerks/validate"

	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/studio"
	"github.com/monstercameron/CashFlux/internal/kernel/workflows"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

func TestDecimalTextUsesDotDecimal(t *testing.T) {
	ctx := context.Background()
	for _, tc := range []struct {
		in   float64
		want string
	}{
		{21.2, "21.2"},
		{4.93, "4.93"},
		{5296.17, "5,296.17"},
		{100, "100"},
	} {
		if got := decimalText(ctx, tc.in); got != tc.want {
			t.Errorf("decimalText(%v) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestUntitledTilePreviewHasFallbackHeadingAndChartLabel(t *testing.T) {
	var ctx context.Context
	mux := router.New()
	mux.Handle("/t", func(c context.Context, _ *router.Context) h.Node {
		ctx = c
		shown := studio.Shown{
			Title:  "",
			Points: []studio.Point{{Value: &studio.Value{Kind: studio.Number, Hundredths: 500}}},
		}
		l := source{}.still(c, shown)
		return h.Div(l.panel(c, 2), monthBars(c, shown, false, false))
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
	_ = ctx
	h2 := dom.QueryAll("h2")
	if len(h2) == 0 || strings.TrimSpace(h2[0].Text()) == "" {
		t.Fatalf("untitled preview h2 is empty: %v", h2)
	}
	if got := strings.TrimSpace(h2[0].Text()); got != "Untitled tile" {
		t.Errorf("untitled preview h2 = %q, want Untitled tile", got)
	}
	if len(dom.QueryAll(`[aria-label=""]`)) > 0 {
		t.Errorf("found empty aria-label in untitled chart markup")
	}
}

func TestStepChoiceDefaultsSyncWhenKindChanges(t *testing.T) {
	p := &page{worked: rx.NewEqual([]studio.StepShown{}, nil)}
	tile := validate.NewTypedForm(context.Background(), studio.Draft{Steps: []studio.Step{{ID: "n1", Kind: studio.Take, Of: studio.Transactions}}})
	step := validate.NewTypedForm(context.Background(), studio.Step{ID: "n1", Kind: studio.Take, Of: studio.Transactions})
	fields := p.stepFields(context.Background(), step, tile, studio.Form{})
	find := func(name string) widgets.FormField[studio.Step] {
		for _, f := range fields {
			if f.Name == name {
				return f
			}
		}
		t.Fatalf("field %q not found", name)
		return widgets.FormField[studio.Step]{}
	}
	kind := find("kind")
	for _, tc := range []struct {
		kind  string
		field string
		want  string
	}{
		{string(studio.Keep), "test", string(studio.Is)},
		{string(studio.AddUp), "sum", string(studio.Added)},
		{string(studio.Button), "press", string(studio.ApplyRules)},
		{string(studio.Take), "of", string(studio.Transactions)},
		{string(studio.Show), "list.rows", "5"},
	} {
		kind.Binding.Set(tc.kind)
		got := find(tc.field).Binding.Value.Peek()
		if got != tc.want {
			t.Errorf("after kind=%q, field %q binding value = %q, want %q", tc.kind, tc.field, got, tc.want)
		}
	}
}

func TestFlowFieldErrorsMapsActionAndTriggerProblems(t *testing.T) {
	err := &kernel.InvalidError{Problems: []kernel.Problem{
		{Field: "actions.0.kind", Code: workflows.ProblemNeedsTransaction},
		{Field: "actions.1.amount", Code: workflows.ProblemTransferAmount},
		{Field: "", Code: workflows.ProblemTransferTrigger},
		{Field: "", Code: workflows.ProblemActions},
		{Field: "name", Code: workflows.ProblemName},
	}}
	mapped := flowFieldErrors(err).(*kernel.InvalidError)
	want := []string{"start.kind", "actions", "start.kind", "actions", "name"}
	if len(mapped.Problems) != len(want) {
		t.Fatalf("got %d problems, want %d", len(mapped.Problems), len(want))
	}
	for i, w := range want {
		if got := mapped.Problems[i].Field; got != w {
			t.Errorf("problem %d field = %q, want %q", i, got, w)
		}
	}
}

func TestFlowStartClearsTransactionConditionWhenLeavingTxnAdded(t *testing.T) {
	form := workflows.Form{
		Figures: []workflows.Compared{{Name: "txn_abs", Title: "Size", Kind: workflows.Amount, OfTransaction: true}},
	}
	draft := workflows.Draft{
		Start: workflows.Start{Kind: workflows.StartTxnAdded},
		Only:  &workflows.Clause{Name: "txn_abs", Is: workflows.More},
	}
	model := validate.NewTypedForm(context.Background(), draft)
	fields := flowFields(model, form)
	for _, f := range fields {
		if f.Name == "start.kind" {
			f.Binding.Set(string(workflows.StartManual))
			if got := model.Peek().Only; got != nil {
				t.Fatalf("expected transaction-only clause to be cleared when start.kind becomes manual, got %+v", got)
			}
			return
		}
	}
	t.Fatal("start.kind field not found")
}
