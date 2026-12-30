// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package design_test

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/monstercameron/GoWebFrameWerks/app"
	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/router"
	"github.com/monstercameron/GoWebFrameWerks/testkit"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/webui/design"
	"github.com/monstercameron/CashFlux/internal/webui/webuitest"
)

func TestEditorButtonsInOneRow(t *testing.T) {
	app := webuitest.New(t)
	kerneltest.Seed(t, app.Fixture, kernel.Events, domain.Event{ID: "ev1", Name: "Trip"})
	remove := func(ctx context.Context) (kernel.Receipt, error) {
		return app.Kernel.Do(ctx, kernel.Command{Name: "test.remove", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
			_, err := kernel.Delete(tx, kernel.Events, "ev1")
			return err
		}})
	}
	store := &saver{}
	s := draw(t, app, func(ctx context.Context) h.Node {
		return design.Editor(ctx, design.EditorOpts[record]{
			Initial: savings(), Fields: recordFields, Save: store.save, Close: store.close,
			SaveLabel: kit.Lit("Save"), Saved: kit.Lit("Saved"),
			Remove: remove, RemoveLabel: kit.Lit("Delete"), Removed: kit.Lit("Deleted"),
		})
	})

	row := s.QueryAll("[data-form-room] form > div > button")
	var labels []string
	for _, b := range row {
		labels = append(labels, strings.TrimSpace(b.Text()))
	}
	if !slices.Equal(labels, []string{"Delete", "Cancel", "Save"}) {
		t.Fatalf("buttons = %v, want [Delete Cancel Save]", labels)
	}
	if _, aside := row[0].Attr("data-aside"); !aside {
		t.Error("Delete does not carry data-aside")
	}
	if _, aside := row[1].Attr("data-aside"); aside {
		t.Error("Cancel unexpectedly carries data-aside")
	}

	s.Press("button", "Delete")
	s.WaitFor("the form to close", store.done)
	if len(kerneltest.All(t, app.Fixture, kernel.Events)) != 0 {
		t.Fatal("event was not deleted")
	}
	s.Press("button", "Undo")
	s.WaitFor("the event to return", func() bool { return len(kerneltest.All(t, app.Fixture, kernel.Events)) == 1 })
}

func TestEditorMultipleAsideButtons(t *testing.T) {
	store := &saver{}
	s := draw(t, webuitest.New(t), func(ctx context.Context) h.Node {
		return design.Editor(ctx, design.EditorOpts[record]{
			Initial: savings(), Fields: recordFields, Save: store.save, Close: store.close,
			SaveLabel: kit.Lit("Save"), Saved: kit.Lit("Saved"),
			Actions: []widgets.Action{
				{ID: "later", Label: kit.Lit("Not now"), OnClick: func() {}},
				{ID: "nothing", Label: kit.Lit("Nothing to do"), OnClick: func() {}},
			},
		})
	})
	var labels []string
	var asides []bool
	for _, el := range s.QueryAll("[data-form-room] form > div > button") {
		labels = append(labels, strings.TrimSpace(el.Text()))
		_, aside := el.Attr("data-aside")
		asides = append(asides, aside)
	}
	wantLabels := []string{"Not now", "Nothing to do", "Cancel", "Save"}
	wantAsides := []bool{true, true, false, false}
	if !slices.Equal(labels, wantLabels) || !slices.Equal(asides, wantAsides) {
		t.Errorf("got labels=%v asides=%v, want %v %v", labels, asides, wantLabels, wantAsides)
	}
}

func TestButtonRowRules(t *testing.T) {
	mux := router.New()
	mux.Handle("/t", func(ctx context.Context, _ *router.Context) h.Node { return h.Div() })
	page := testkit.RenderSSR(t, app.New(mux, app.WithGlobalCSS(design.GlobalCSS(design.Theme())...)), "/t")
	css := strings.ReplaceAll(page.CSS, " ", "")
	for _, want := range []string{
		"[data-button-row]>*",
		`[data-workbench][data-sticky-footer]:not([role="dialog"]*)`,
		`[data-workbench][data-form-room]form[data-form-sticky]>[data-form-actions="true"]:not([role="dialog"]*)`,
		"position:static",
		"background:transparent",
		`[role="dialog"][data-form-room]form[data-form-sticky]>[data-form-actions="true"]`,
		"[data-aside]:has(+:not([data-aside]))",
		`[data-notice]>[aria-hidden]~[data-placement]:not([data-placement="trailing"])`,
		"padding-inline-start:0",
		`[data-notice][data-in="alert"]`,
	} {
		if !strings.Contains(css, want) {
			t.Errorf("GlobalCSS missing selector %q", want)
		}
	}
	// Ensure a notice has the data-notice attribute on its root element.
	s := draw(t, webuitest.New(t), func(ctx context.Context) h.Node {
		return design.Notice(ctx, widgets.AlertOpts{Tone: widgets.ToneWarning, Text: kit.Lit("Heads up"), Actions: []widgets.Action{{ID: "go", Label: kit.Lit("Go")}}})
	})
	if len(s.QueryAll("[data-notice]")) != 1 {
		t.Error("Notice did not render [data-notice]")
	}
}

func TestStickyBarCoversDrawerBottomRing(t *testing.T) {
	mux := router.New()
	mux.Handle("/t", func(ctx context.Context, _ *router.Context) h.Node {
		return design.StickyFooter(ctx, nil, kit.Button(ctx, kit.ButtonOpts{Label: kit.Lit("Save")}))
	})
	page := testkit.RenderSSR(t, app.New(mux, app.WithGlobalCSS(design.GlobalCSS(design.Theme())...)), "/t")
	got := strings.ReplaceAll(page.CSS, " ", "")
	for _, want := range []string{
		"position:sticky",
		"inset-block-end:calc(-1*max(var(--fw-space-xs),var(--w-ring,var(--fw-space-2xs))))",
		"margin:var(--fw-space-sm)calc(-1*var(--fw-space-xs))calc(-1*max(var(--fw-space-xs),var(--w-ring,var(--fw-space-2xs))))",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("stickyBarStyle missing %q in:\n%s", want, got)
		}
	}
	if !strings.Contains(page.HTML, "data-sticky-footer") {
		t.Error("StickyFooter did not render data-sticky-footer attribute")
	}
}

func TestWithMoreStaysOnOneLine(t *testing.T) {
	mux := router.New()
	mux.Handle("/t", func(ctx context.Context, _ *router.Context) h.Node {
		return design.Record(ctx, design.RecordOpts{
			Main:    &widgets.Action{ID: "edit", Label: kit.Lit("Edit")},
			Actions: []widgets.Action{{ID: "cat", Label: kit.Lit("Change category")}},
			More:    []widgets.MenuEntry{{ID: "dup", Label: kit.Lit("Duplicate")}},
		})
	})
	page := testkit.RenderSSR(t, app.New(mux, app.WithGlobalCSS(design.GlobalCSS(design.Theme())...)), "/t")
	got := strings.ReplaceAll(page.CSS, " ", "")
	for _, want := range []string{
		"flex-wrap:nowrap",
		"[data-button-row]>[data-with-more]",
		"flex:10auto",
		"max-inline-size:100%",
		`[data-with-more][aria-haspopup="menu"]`,
		`[data-with-more][aria-haspopup="menu"]>*`,
		`[data-actions][aria-haspopup="menu"]`,
		`[data-actions][aria-haspopup="menu"]>*`,
		"white-space:nowrap",
		"flex:none",
		"inline-size:max-content",
		"min-inline-size:max-content",
		"overflow-wrap:normal",
		"word-break:normal",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("withMore CSS missing %q", want)
		}
	}
}
