// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package design

import (
	"context"
	"strings"
	"sync"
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

// TestDrawerReopenedWhileClosingStartsFresh guards against reopening the same drawer key (such as
// clicking "Add account" again right after saving one) while the closing drawer body is still
// mounted during its slide-out transition. The reopened form must start empty, accept Cancel, and
// save a second record instead of reusing the closed, already-saved Editor.
func TestDrawerReopenedWhileClosingStartsFresh(t *testing.T) {
	prev := drawerSurface
	drawerSurface = func(ctx context.Context, o widgets.DrawerOpts) h.Node {
		// Keep Body mounted across Open true -> false -> true, matching a browser whose slide-out
		// transition has not yet unmounted the surface when the same drawer opens again.
		return h.Div(h.Role("dialog"), o.Body(ctx))
	}
	t.Cleanup(func() { drawerSurface = prev })

	openKey := rx.New("open new")
	var (
		mu    sync.Mutex
		saved []string
	)
	savedNames := func() []string {
		mu.Lock()
		defer mu.Unlock()
		return append([]string(nil), saved...)
	}

	mux := router.New()
	mux.Handle("/t", func(ctx context.Context, _ *router.Context) h.Node {
		return Drawer(ctx, DrawerOpts{
			Key:   openKey.Get,
			Close: func() { openKey.Set("") },
			Title: func(string) kit.Text { return kit.Lit("Add") },
			Body: func(ctx context.Context, _ string, close func()) h.Node {
				return Editor(ctx, EditorOpts[string]{
					Initial:   "",
					SaveLabel: kit.Lit("Add item"),
					Saved:     kit.Lit("Added"),
					Close:     close,
					Fields: func(m *validate.TypedForm[string]) []widgets.FormField[string] {
						return []widgets.FormField[string]{
							TextInput(m, widgets.Field{Name: "name", Label: kit.Lit("Name"), Required: true},
								func(s string) string { return s },
								func(s *string, v string) { *s = v }),
						}
					},
					Save: func(_ context.Context, name string) (kernel.Receipt, error) {
						mu.Lock()
						saved = append(saved, name)
						mu.Unlock()
						return kernel.Receipt{Command: "test.add"}, nil
					},
				})
			},
		})
	})

	bundle := Bundle()
	ui := app.New(mux, app.WithSetup(func(ctx context.Context) context.Context {
		ctx = i18n.WithBundle(ctx, bundle)
		ctx = i18n.WithLocale(ctx, "en")
		return Provide(ctx, &Runtime{Commits: rx.New(uint64(0))})
	}))
	env := testkit.New(t, testkit.WithApp(ui))
	dom := env.HydrateSSR("/t")
	env.Flush()

	wait := func(what string, cond func() bool) {
		t.Helper()
		deadline := time.Now().Add(time.Second)
		for !cond() && time.Now().Before(deadline) {
			time.Sleep(5 * time.Millisecond)
			env.Flush()
		}
		if !cond() {
			t.Fatalf("timed out waiting for %s (saved=%v key=%q)", what, savedNames(), openKey.Peek())
		}
	}
	inputValue := func() string {
		all := dom.QueryAll(`[role="dialog"] input`)
		if len(all) == 0 {
			t.Fatal("dialog input not found")
		}
		return all[0].Value()
	}
	typeName := func(v string) {
		all := dom.QueryAll(`[role="dialog"] input`)
		if len(all) == 0 {
			t.Fatal("dialog input not found")
		}
		all[0].Input(v)
	}

	// Save the first item; Close clears openKey while the surface stays mounted.
	typeName("Checking")
	clickButton(t, dom, "Add item")
	wait("first save", func() bool { return len(savedNames()) == 1 && openKey.Peek() == "" })

	// The key is empty as soon as the save sets it, which can be before the drawer has seen it.
	// In a browser both happen in one turn; here the save runs beside the test, so let it finish.
	env.Flush()
	// Reopen the exact same drawer key before the closing surface unmounts.
	openKey.Set("open new")
	env.Flush()
	if got := inputValue(); got != "" {
		t.Fatalf("reopened form still holds %q from the saved record", got)
	}

	// Cancel must close the reopened form (not stay stuck in leaving state).
	clickButton(t, dom, "Cancel")
	env.Flush()
	if openKey.Peek() != "" {
		t.Fatalf("Cancel did not close reopened drawer; key=%q", openKey.Peek())
	}

	// Reopening again and saving a second item must work.
	openKey.Set("open new")
	env.Flush()
	typeName("Savings")
	clickButton(t, dom, "Add item")
	wait("second save", func() bool { return len(savedNames()) == 2 && openKey.Peek() == "" })
	got := savedNames()
	if got[0] != "Checking" || got[1] != "Savings" {
		t.Fatalf("saved = %v, want [Checking Savings] (buttons: %v)", got, buttonTexts(dom))
	}
}

func buttonTexts(dom *testkit.TestDOM) []string {
	var out []string
	for _, btn := range dom.QueryAll("button") {
		out = append(out, strings.TrimSpace(btn.Text()))
	}
	return out
}
