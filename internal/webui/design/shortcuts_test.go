// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package design

import (
	"context"
	"strings"
	"testing"

	"github.com/monstercameron/GoWebFrameWerks/app"
	"github.com/monstercameron/GoWebFrameWerks/css"
	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/router"
	"github.com/monstercameron/GoWebFrameWerks/rx"
	"github.com/monstercameron/GoWebFrameWerks/testkit"
)

func TestSingleKeyShortcutsToggle(t *testing.T) {
	var appCtx context.Context
	singleFired, chordFired := 0, 0
	mux := router.New()
	mux.Handle("/", func(ctx context.Context, _ *router.Context) h.Node {
		appCtx = Provide(ctx, &Runtime{Commits: rx.New(uint64(0))})
		return h.WithContext(appCtx, h.Div(
			SingleKeyShortcut(appCtx, KeyAdd, func(h.Event) { singleFired++ }, h.SkipEditable()),
			SingleKeyShortcut(appCtx, KeySearch, func(h.Event) { singleFired++ }, h.SkipEditable()),
			SingleKeyShortcut(appCtx, KeyPages, func(h.Event) { singleFired++ }, h.SkipEditable()),
			SingleKeyShortcut(appCtx, KeyHelp, func(h.Event) { singleFired++ }, h.SkipEditable()),
			SingleKeyShortcut(appCtx, KeyFind, func(h.Event) { chordFired++ }),
			h.T("ok"),
		))
	})
	dom := testkit.New(t, testkit.WithApp(app.New(mux))).MountApp()

	if !SingleKeysEnabled(appCtx)(rx.Untracked()) {
		t.Fatal("single-key shortcuts should default to enabled")
	}
	for _, key := range []string{"n", "/", "g", "?"} {
		dom.DispatchDocumentEventData("keydown", testkit.EventData{Key: key})
	}
	if singleFired != 4 {
		t.Fatalf("enabled: singleFired = %d, want 4", singleFired)
	}

	SetSingleKeysEnabled(appCtx, false)
	dom.Flush()
	if SingleKeysEnabled(appCtx)(rx.Untracked()) {
		t.Fatal("expected single-key shortcuts to be disabled")
	}
	for _, key := range []string{"n", "/", "g", "?"} {
		if dom.DispatchDocumentEventData("keydown", testkit.EventData{Key: key}) {
			t.Errorf("disabled single-key %q unexpectedly called PreventDefault", key)
		}
	}
	if singleFired != 4 {
		t.Fatalf("disabled: singleFired = %d, want 4 (unchanged)", singleFired)
	}

	// Modifier chord (Ctrl+K) remains active when single-key shortcuts are off.
	dom.DispatchDocumentEventData("keydown", testkit.EventData{Key: "k", CtrlKey: true})
	if chordFired != 1 {
		t.Fatalf("chordFired = %d, want 1", chordFired)
	}

	SetSingleKeysEnabled(appCtx, true)
	dom.Flush()
	dom.DispatchDocumentEventData("keydown", testkit.EventData{Key: "n"})
	if singleFired != 5 {
		t.Fatalf("re-enabled: singleFired = %d, want 5", singleFired)
	}
}

func TestDirtyLeaveOptionsLocalized(t *testing.T) {
	bundle := Bundle()
	bundle.AddCatalog("es", i18n.Catalog{Messages: map[string]string{
		"web.unsaved.leave": "Tienes cambios sin guardar. ¿Salir de todos modos?",
	}})
	enCtx := i18n.WithLocale(i18n.WithBundle(context.Background(), bundle), "en")
	esCtx := i18n.WithLocale(i18n.WithBundle(context.Background(), bundle), "es")
	if got := dirtyLeaveOptions(enCtx); got.Message != "You have unsaved changes. Leave anyway?" || !got.IncludeBeforeUnload {
		t.Errorf("en dirtyLeaveOptions = %+v", got)
	}
	if got := dirtyLeaveOptions(esCtx); got.Message != "Tienes cambios sin guardar. ¿Salir de todos modos?" || !got.IncludeBeforeUnload {
		t.Errorf("es dirtyLeaveOptions = %+v", got)
	}
}

func TestToastFocusTargetFallback(t *testing.T) {
	bodyRef, regionRef, leftRef, detachedRef := &h.ElRef{}, &h.ElRef{}, &h.ElRef{}, &h.ElRef{}
	mux := router.New()
	mux.Handle("/", func(context.Context, *router.Context) h.Node {
		return h.Div(h.Ref(bodyRef),
			h.Main(
				h.Div(h.Data("page", ""),
					h.H1(h.Data("kind", "page-title"), h.TabIndex(-1), h.T("Title")),
					h.Button(h.Data("kind", "origin"), h.Ref(leftRef), h.T("Delete")),
				),
			),
			h.Div(h.Data("toast-width", ""), h.Ref(regionRef)),
		)
	})
	testkit.New(t, testkit.WithApp(app.New(mux))).MountApp()
	m := &Toaster{region: regionRef, left: leftRef}
	if got := m.focusTarget(bodyRef); got != leftRef {
		t.Fatalf("expected connected m.left, got %v", got)
	}
	// When the originating element is gone (e.g. closed drawer), fall back to the page h1 instead of body.
	m.left = detachedRef
	got := m.focusTarget(bodyRef)
	if got == nil || !got.IsConnected() {
		t.Fatal("expected connected fallback focus target")
	}
	if kind := got.Data("kind"); kind != "page-title" {
		t.Errorf("fallback focus target kind = %q, want page-title", kind)
	}
}

func TestRowKeysHonorSingleKeyPreference(t *testing.T) {
	var appCtx context.Context
	fired := 0
	mux := router.New()
	mux.Handle("/", func(ctx context.Context, _ *router.Context) h.Node {
		appCtx = Provide(ctx, &Runtime{Commits: rx.New(uint64(0))})
		return h.WithContext(appCtx, h.Button(
			h.Type("button"),
			h.Data("kind", "row"),
			RowKeys(appCtx, "tx-1", map[string]func(string){"e": func(string) { fired++ }}),
			h.T("Coffee"),
		))
	})
	dom := testkit.New(t, testkit.WithApp(app.New(mux))).MountApp()
	btn := dom.QueryAll(`[data-kind="row"]`)[0]

	btn.DispatchEventData("keydown", testkit.EventData{Key: "e"})
	if fired != 1 {
		t.Fatalf("enabled: fired = %d, want 1", fired)
	}
	SetSingleKeysEnabled(appCtx, false)
	dom.Flush()
	if btn.DispatchEventData("keydown", testkit.EventData{Key: "e"}) {
		t.Fatal("disabled RowKeys unexpectedly called PreventDefault")
	}
	if fired != 1 {
		t.Fatalf("disabled: fired = %d, want 1", fired)
	}
	SetSingleKeysEnabled(appCtx, true)
	dom.Flush()
	btn.DispatchEventData("keydown", testkit.EventData{Key: "e"})
	if fired != 2 {
		t.Fatalf("re-enabled: fired = %d, want 2", fired)
	}
}

func TestRound3DesignSheetCSS(t *testing.T) {
	mux := router.New()
	mux.Handle("/t", func(context.Context, *router.Context) h.Node {
		return h.Div(
			h.Div(flowTrack.Sheet()),
			h.Div(wayRow.Sheet()),
			h.Div(wayUnder.Sheet()),
			h.Div(leadNoteStyle.Sheet()),
			h.Div(numTableStyle.Sheet()),
			h.Div(attentionLineStyle.Sheet()),
			h.Div(attentionActionStyle.Sheet()),
			h.Div(dialSays.Sheet()),
			h.Div(dockButton.Sheet()),
		)
	})
	rendered := strings.ReplaceAll(testkit.RenderSSR(t, app.New(mux), "/t").CSS, " ", "")
	for _, want := range []string{
		"background:var(--flow-track,var(--fw-border))",
		"var(--fw-surface-hover)",
		"--way-track-ring:inset0001pxvar(--fw-border-strong)",
		"line-height:var(--fw-leading-normal)",
		"grid-template-columns:autominmax",
		"grid-column:2;justify-self:start",
		"min-width:0;max-width:100%",
		`[data-now="false"]{display:none`,
	} {
		if !strings.Contains(rendered, want) {
			t.Errorf("rendered sheet CSS missing %s in:\n%s", want, rendered)
		}
	}
}

func TestKeyToastHasNoSpaces(t *testing.T) {
	if strings.Contains(KeyToast, " ") {
		t.Errorf("KeyToast = %q must not contain spaces", KeyToast)
	}
	if KeyToastAlt == "" || strings.Contains(KeyToastAlt, " ") {
		t.Errorf("KeyToastAlt = %q must be a single shortcut token", KeyToastAlt)
	}
}

func TestForcedColorsAndRound5Styles(t *testing.T) {
	forcedCSS := strings.ReplaceAll(css.RenderGlobalCSS(contrast()), " ", "")
	for _, want := range []string{
		`:is(select,input,textarea):focus-visible{outline:2pxsolidHighlight;outline-offset:2px`,
		`select:focus{outline:2pxsolidHighlight;outline-offset:2px`,
	} {
		if !strings.Contains(forcedCSS, want) {
			t.Errorf("contrast() missing %s in:\n%s", want, forcedCSS)
		}
	}
	mux := router.New()
	mux.Handle("/t", func(context.Context, *router.Context) h.Node {
		return h.Div(
			h.Div(leadStyle.Sheet()),
			h.Div(linkStyle.Sheet()),
			h.Div(numTableVal.Sheet()),
			h.Div(tileStyle.Sheet()),
			h.Div(dockButton.Sheet()),
		)
	})
	rendered := strings.ReplaceAll(testkit.RenderSSR(t, app.New(mux), "/t").CSS, " ", "")
	for _, want := range []string{
		"overflow-wrap:break-word",
		"opacity:0.5;text-decoration:none;cursor:default",
		"white-space:normal;overflow-wrap:break-word",
		"(max-width:18rem)",
		"grid-template-columns:minmax(0,1fr)",
	} {
		if !strings.Contains(rendered, want) {
			t.Errorf("Round 5 sheet CSS missing %s in:\n%s", want, rendered)
		}
	}
}

func TestStartInFormSkipsBareHeading(t *testing.T) {
	dialogRef := &h.ElRef{}
	mux := router.New()
	mux.Handle("/", func(context.Context, *router.Context) h.Node {
		return h.Div(h.Ref(dialogRef), h.Role("dialog"),
			h.H2(h.T("Drawer title")),
			h.Div(
				h.Div(h.Data("record", ""),
					h.H2(h.Data("focus-check", "heading"), h.T("Record heading")),
					h.Button(h.Type("button"), h.Data("focus-check", "close-sub"), h.T("Close")),
				),
			),
		)
	})
	testkit.New(t, testkit.WithApp(app.New(mux))).MountApp()
	got := focusDrawerFallback(dialogRef, nil)
	if got == nil || got.Data("focus-check") != "close-sub" {
		t.Fatalf("expected focusDrawerFallback to pick close-sub button, got %v", got)
	}
}

func TestPickToastStopTargetsNewestAction(t *testing.T) {
	errDismiss, undoBtn, undoDismiss, infoDismiss := &h.ElRef{}, &h.ElRef{}, &h.ElRef{}, &h.ElRef{}
	mux := router.New()
	mux.Handle("/", func(context.Context, *router.Context) h.Node {
		return h.Div(
			h.Button(h.Ref(errDismiss), h.Attr("data-icon", "true"), h.Aria("label", "Dismiss"), h.T("\u00d7")),
			h.Button(h.Ref(undoBtn), h.T("Undo")),
			h.Button(h.Ref(undoDismiss), h.Attr("data-icon", "true"), h.Aria("label", "Dismiss"), h.T("\u00d7")),
			h.Button(h.Ref(infoDismiss), h.Attr("data-icon", "true"), h.Aria("label", "Dismiss"), h.T("\u00d7")),
		)
	})
	testkit.New(t, testkit.WithApp(app.New(mux))).MountApp()
	if got := pickToastStop([]*h.ElRef{errDismiss, undoBtn, undoDismiss, infoDismiss}); got != undoBtn {
		t.Fatalf("expected newest action button (Undo), got icon=%q", got.Data("icon"))
	}
	if got := pickToastStop([]*h.ElRef{errDismiss, infoDismiss}); got != infoDismiss {
		t.Fatalf("expected fallback to newest dismiss button when no action toast exists")
	}
}

// The question before leaving is asked in the language of now, also over a sheet that stays as it is when the
// language changes, such as the plan of a month.
func TestTheQuestionBeforeLeavingFollowsTheLanguage(t *testing.T) {
	asked := map[string]bool{}
	guardDirty = func(_ context.Context, _ rx.Getter[bool], o ...router.DirtyLeaveOptions) func() {
		asked[o[0].Message] = true
		return func() { delete(asked, o[0].Message) }
	}
	t.Cleanup(func() { guardDirty = router.GuardDirty; SetLanguage("en") })
	bundle := Bundle()
	bundle.AddCatalog("es", i18n.Catalog{Messages: map[string]string{"web.unsaved.leave": "¿Salir?"}})
	ctx, owner := rx.NewRootContext(i18n.WithLocale(i18n.WithBundle(t.Context(), bundle), "en"))
	defer owner.Dispose()
	ctx = Provide(ctx, &Runtime{Commits: rx.New(uint64(0))})
	GuardDirty(ctx, rx.Const(true))
	ChangeTongue(ctx, "es", Dates())
	rx.Flush(ctx)
	if !asked["¿Salir?"] || len(asked) != 1 {
		t.Errorf("somebody who leaves is asked %v", asked)
	}
}
