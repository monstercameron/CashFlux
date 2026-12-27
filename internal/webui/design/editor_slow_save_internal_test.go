// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package design

import (
	"context"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/app"
	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/router"
	"github.com/monstercameron/GoWebFrameWerks/rx"
	"github.com/monstercameron/GoWebFrameWerks/testkit"
	"github.com/monstercameron/GoWebFrameWerks/validate"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel"
)

func clickButton(t *testing.T, dom *testkit.TestDOM, label string) {
	t.Helper()
	for _, btn := range dom.QueryAll("button") {
		if strings.TrimSpace(btn.Text()) == label {
			btn.Click()
			return
		}
	}
	t.Fatalf("button %q not found in %q", label, dom.Text())
}

// TestEditorSlowSaveAllowsClosingAndNeverClosesAnotherRecord pins #856:
// while a save is pending, Cancel and Escape are ignored; after slowSaveAfter, a status note
// appears and Cancel/Escape work again without aborting the write; a late completion never closes
// a drawer opened for another record.
func TestEditorSlowSaveAllowsClosingAndNeverClosesAnotherRecord(t *testing.T) {
	prev := slowSaveAfter
	slowSaveAfter = 40 * time.Millisecond
	t.Cleanup(func() { slowSaveAfter = prev })

	openKey := rx.New("")
	mounted := rx.New(false)
	started := make(chan struct{}, 2)
	release := make(chan struct{})
	var saveCtxCanceled atomic.Bool
	var saveFinished atomic.Bool

	mux := router.New()
	mux.Handle("/t", func(ctx context.Context, _ *router.Context) h.Node {
		return h.Div(
			h.Div(h.ID("modal-root")),
			h.If(mounted.Get, func(ctx context.Context) h.Node {
				return Drawer(ctx, DrawerOpts{
					Key:   openKey.Get,
					Close: func() { openKey.Set("") },
					Title: func(key string) kit.Text { return kit.Lit(key) },
					Body: func(ctx context.Context, key string, close func()) h.Node {
						return Editor(ctx, EditorOpts[string]{
							Initial:   key,
							SaveLabel: kit.Lit("Save"),
							Saved:     kit.Lit("Saved"),
							Close:     close,
							Fields: func(m *validate.TypedForm[string]) []widgets.FormField[string] {
								return []widgets.FormField[string]{
									TextInput(m, widgets.Field{Name: "name", Label: kit.Lit("Name")},
										func(s string) string { return s },
										func(s *string, v string) { *s = v }),
								}
							},
							Save: func(saveCtx context.Context, _ string) (kernel.Receipt, error) {
								if key == "new" {
									started <- struct{}{}
									<-release
									saveCtxCanceled.Store(saveCtx.Err() != nil)
									saveFinished.Store(true)
								}
								return kernel.Receipt{Command: "test.save"}, nil
							},
						})
					},
				})
			}),
		)
	})

	bundle := Bundle()
	ui := app.New(mux, app.WithSetup(func(ctx context.Context) context.Context {
		ctx = i18n.WithBundle(ctx, bundle)
		ctx = i18n.WithLocale(ctx, "en")
		return Provide(ctx, &Runtime{Commits: rx.New(uint64(0))})
	}))
	env := testkit.New(t, testkit.WithApp(ui))
	dom := env.HydrateSSR("/t")
	mounted.Set(true)
	openKey.Set("new")
	env.Flush()

	// Start a slow save on "new".
	clickButton(t, dom, "Save")
	env.Flush()
	select {
	case <-started:
	case <-time.After(time.Second):
		t.Fatal("save did not start")
	}

	// Before slowSaveAfter, Cancel and Escape must be ignored.
	clickButton(t, dom, "Cancel")
	dom.DispatchDocumentEventData("keydown", testkit.EventData{Key: "Escape"})
	env.Flush()
	if got := openKey.Peek(); got != "new" {
		t.Fatalf("Cancel/Escape closed drawer during pending save: key=%q", got)
	}

	// Past slowSaveAfter, the slow-save note appears and Cancel works again.
	deadline := time.Now().Add(time.Second)
	for !strings.Contains(dom.Text(), "Saving takes longer than usual.") && time.Now().Before(deadline) {
		time.Sleep(15 * time.Millisecond)
		env.Flush()
	}
	if !strings.Contains(dom.Text(), "Saving takes longer than usual.") {
		t.Fatalf("expected slow-save note after %v, got %q", slowSaveAfter, dom.Text())
	}

	clickButton(t, dom, "Cancel")
	env.Flush()
	if got := openKey.Peek(); got != "" {
		t.Fatalf("Cancel did not close drawer after slow-save delay: key=%q", got)
	}

	// Reopen the drawer for another record before the first save finishes.
	openKey.Set("open second")
	env.Flush()

	// Let the first save finish; it must not have been aborted and must not close "open second".
	close(release)
	deadline = time.Now().Add(time.Second)
	for !saveFinished.Load() && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	time.Sleep(30 * time.Millisecond)
	env.Flush()

	if saveCtxCanceled.Load() {
		t.Fatal("closing the drawer after slow-save delay canceled the in-flight save")
	}
	if got := openKey.Peek(); got != "open second" {
		t.Fatalf("late completion of first save closed the newly opened drawer: key=%q", got)
	}
}
