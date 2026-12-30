// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package design

import (
	"context"
	"sync/atomic"
	"testing"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/app"
	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/router"
	"github.com/monstercameron/GoWebFrameWerks/rx"
	"github.com/monstercameron/GoWebFrameWerks/testkit"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
)

func TestDeferRecordBodyDistinguishesFormsFromRecords(t *testing.T) {
	forms := []struct {
		id, key string
	}{
		{filtersID, "filters"},
		{timeID, "time"},
		{recordID, "new"},
		{recordID, "open new"},
		{recordID, "open=new"},
		{recordID, "edit tx-1"},
		{recordID, "edit=acct-1"},
		{recordID, "pay rec-1"},
		{recordID, "cover=bgt-1"},
		{recordID, "open=plan"},
		{recordID, "open=transfer"},
		{recordID, "open=aside"},
		{recordID, "view=workflows&open=new"},
	}
	for _, tc := range forms {
		if deferRecordBody(tc.id, tc.key) {
			t.Errorf("deferRecordBody(%q, %q) = true, want false (form must draw at once)", tc.id, tc.key)
		}
	}
	records := []string{
		"open tx-123",
		"open=acct-checking",
		"open=rec-gym",
		"look",
		"notif-42",
		"doc-7",
	}
	for _, key := range records {
		if !deferRecordBody(recordID, key) {
			t.Errorf("deferRecordBody(%q, %q) = false, want true (record drawer waits for first paint)", recordID, key)
		}
	}
}

func TestNewFormDrawerBuffersKeysWhileLoadingAndIgnoresSpaceEnter(t *testing.T) {
	openKey := rx.New("")
	release := make(chan struct{})
	closed := false
	value := rx.New("")

	started := rx.New(false)
	mux := router.New()
	mux.Layout(func(ctx context.Context, _ *router.Context, outlet h.Node) h.Node {
		return h.Div(h.If(started.Get, func(context.Context) h.Node { return outlet }), h.Div(h.ID("modal-root")))
	}, func(mux *router.Mux) {
		mux.Handle("/t", func(ctx context.Context, rc *router.Context) h.Node {
			return h.Div(
				Page(ctx, PageOpts{
					Title: kit.Lit("Transactions"),
					Keys:  map[string]func(){KeyAdd: func() { rc.SetQuery(OpenKey, OpenNew) }},
					Body:  func(context.Context) h.Node { return h.P(h.T("List")) },
				}),
				Drawer(ctx, DrawerOpts{
					Key:   openKey.Get,
					Close: func() { closed = true; openKey.Set(""); rc.SetQuery(OpenKey, "") },
					Title: func(string) kit.Text { return kit.Lit("Add transaction") },
					Body: func(ctx context.Context, _ string, _ func()) h.Node {
						data := Read(ctx, func(ctx context.Context) (string, error) {
							select {
							case <-release:
								return "ready", nil
							case <-ctx.Done():
								return "", ctx.Err()
							}
						})
						return Load(ctx, LoadOpts[string]{
							Data:  data,
							Lines: 4,
							View: func(ctx context.Context, _ rx.Getter[string]) h.Node {
								return kit.TextField(ctx, kit.TextFieldOpts{
									Common: kit.Common{ID: "amt"},
									Label:  kit.Lit("Amount"),
									Value:  value,
								})
							},
						})
					},
				}),
			)
		})
	})
	ui := app.New(mux, app.WithSetup(func(ctx context.Context) context.Context {
		return Provide(ctx, &Runtime{Commits: rx.New(uint64(0))})
	}))
	env := testkit.New(t, testkit.WithApp(ui))
	dom := env.HydrateSSR("/t")
	started.Set(true)
	dom.Flush()

	// Press n: Page arms keyHold before the drawer even opens.
	dom.DispatchDocumentEventData("keydown", testkit.EventData{Key: "n"})
	dom.Flush()

	// Press Space and Enter right after n, then type 1 and 2 before the drawer opens.
	dom.DispatchDocumentEventData("keydown", testkit.EventData{Key: " "})
	dom.DispatchDocumentEventData("keydown", testkit.EventData{Key: "Enter"})
	dom.DispatchDocumentEventData("keydown", testkit.EventData{Key: "1"})
	dom.DispatchDocumentEventData("keydown", testkit.EventData{Key: "2"})
	dom.Flush()

	// Now the drawer opens while its inner Load is still blocked.
	openKey.Set("open new")
	dom.Flush()
	if closed {
		t.Fatal("Space/Enter closed the form drawer")
	}
	if len(dom.QueryAll(`[data-drawer-hold]`)) != 1 {
		t.Fatal("expected neutral [data-drawer-hold] container inside form drawer")
	}
	// Type 5 and 0 while the drawer is open and still loading.
	dom.DispatchDocumentEventData("keydown", testkit.EventData{Key: "5"})
	dom.DispatchDocumentEventData("keydown", testkit.EventData{Key: "0"})
	dom.Flush()

	// Finish loading the form fields.
	close(release)
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		dom.Flush()
		if value.Peek() == "1250" {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if got := value.Peek(); got != "1250" {
		inputs := dom.QueryAll("input")
		inpVal := "<none>"
		if len(inputs) > 0 {
			inpVal = inputs[0].Value()
		}
		t.Fatalf("first field value = %q (dom input=%q, focused=%q, text=%q)", got, inpVal, dom.FocusedID(), dom.Text())
	}
	if closed {
		t.Fatal("drawer unexpectedly closed")
	}
}

func TestEscapeRightAfterNCancelsPendingFormOpen(t *testing.T) {
	openKey := rx.New("")
	var closed atomic.Bool

	started := rx.New(false)
	mux := router.New()
	mux.Layout(func(ctx context.Context, _ *router.Context, outlet h.Node) h.Node {
		return h.Div(h.If(started.Get, func(context.Context) h.Node { return outlet }), h.Div(h.ID("modal-root")))
	}, func(mux *router.Mux) {
		mux.Handle("/t", func(ctx context.Context, rc *router.Context) h.Node {
			return h.Div(
				Page(ctx, PageOpts{
					Title: kit.Lit("Transactions"),
					Keys:  map[string]func(){KeyAdd: func() { rc.SetQuery(OpenKey, OpenNew) }},
					Body:  func(context.Context) h.Node { return h.P(h.T("List")) },
				}),
				Drawer(ctx, DrawerOpts{
					Key:   openKey.Get,
					Close: func() { closed.Store(true); openKey.Set(""); rc.SetQuery(OpenKey, "") },
					Title: func(string) kit.Text { return kit.Lit("Add transaction") },
					Body:  func(context.Context, string, func()) h.Node { return h.Input(h.ID("amt"), h.Type("text")) },
				}),
			)
		})
	})
	ui := app.New(mux, app.WithSetup(func(ctx context.Context) context.Context {
		return Provide(ctx, &Runtime{Commits: rx.New(uint64(0))})
	}))
	env := testkit.New(t, testkit.WithApp(ui))
	dom := env.HydrateSSR("/t")
	started.Set(true)
	dom.Flush()

	dom.DispatchDocumentEventData("keydown", testkit.EventData{Key: "n"})
	dom.DispatchDocumentEventData("keydown", testkit.EventData{Key: "Escape"})
	dom.Flush()

	// Even when the async query resolves after Escape, Drawer cancels and calls Close.
	openKey.Set("open new")
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		dom.Flush()
		if closed.Load() {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if !closed.Load() {
		t.Fatal("expected Escape right after n to cancel opening the drawer")
	}
	if len(dom.QueryAll(`[role="dialog"]`)) != 0 {
		t.Fatal("expected dialog to stay closed after Escape")
	}
}
