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

func TestFocusRowTargetsRecordTitle(t *testing.T) {
	root := &h.ElRef{}
	mux := router.New()
	mux.Handle("/t", func(ctx context.Context, _ *router.Context) h.Node {
		return h.Div(h.Ref(root), Rows(ctx, RowsOpts{
			Label: kit.Lit("Bills"),
			Rows: rx.Const([]Row{
				{ID: "other", Title: "Rent", Href: "?open=other"},
				{ID: "rec-salary", Title: "Paycheck (net)", Href: "?open=rec-salary"},
			}),
		}))
	})
	ui := app.New(mux, app.WithSetup(func(ctx context.Context) context.Context {
		return Provide(ctx, &Runtime{Commits: rx.New(uint64(0))})
	}))
	env := testkit.New(t, testkit.WithApp(ui))
	dom := env.HydrateSSR("/t")
	env.Flush()
	focusRow(root, "rec-salary")
	env.Flush()
	id := dom.FocusedID()
	if id == "" || dom.QueryAll("#" + id)[0].Text() != "Paycheck (net)" {
		t.Fatalf("focused %q, want Paycheck (net)", id)
	}
}

// A drawer that was opened by its address gives the focus back to the title, where it was before. From there the way to
// the record would begin anew. A person who has gone on to something else is left there.
func TestADrawerOpenedByItsAddressLeadsToItsRow(t *testing.T) {
	root, anchor := &h.ElRef{}, &h.ElRef{}
	mux := router.New()
	mux.Handle("/t", func(ctx context.Context, _ *router.Context) h.Node {
		return h.Div(h.Body(h.Ref(root), h.Span(h.Ref(anchor)), h.H1(h.ID("title"), h.T("Bills")), h.Button(h.ID("add"), h.T("Add")), Rows(ctx, RowsOpts{
			Label: kit.Lit("Bills"),
			Rows:  rx.Const([]Row{{ID: "rent", Title: "Rent", Href: "?open=rent"}}),
		})))
	})
	env := testkit.New(t, testkit.WithApp(app.New(mux, app.WithSetup(func(ctx context.Context) context.Context {
		return Provide(ctx, &Runtime{Commits: rx.New(uint64(0))})
	}))))
	dom := env.HydrateSSR("/t")
	env.Flush()
	wireTestFocus(t, dom, &atomic.Bool{})
	root.Find("#add").Focus()
	restoreDrawerFocus(anchor, "rent")
	if got := dom.FocusedID(); got != "add" {
		t.Errorf("the focus was taken from what somebody uses, to %q", got)
	}
	root.Find("#title").Focus()
	restoreDrawerFocus(anchor, "rent")
	if id := dom.FocusedID(); id == "" || dom.QueryAll("#" + id)[0].Text() != "Rent" {
		t.Errorf("the focus is on %q, want the row of the rent", id)
	}
}

func TestFocusRowMatchesOpenQueryWhenRowKeyIsComposite(t *testing.T) {
	root := &h.ElRef{}
	mux := router.New()
	mux.Handle("/t", func(ctx context.Context, _ *router.Context) h.Node {
		return h.Div(h.Ref(root), Rows(ctx, RowsOpts{
			Label: kit.Lit("Bills"),
			Rows: rx.Const([]Row{
				{ID: "rec-gym 20261203", Title: "Gym", Href: "?open=rec-gym"},
				{ID: "rec-salary 20270101", Title: "Paycheck (net)", Href: "?open=rec-salary"},
			}),
		}))
	})
	ui := app.New(mux, app.WithSetup(func(ctx context.Context) context.Context {
		return Provide(ctx, &Runtime{Commits: rx.New(uint64(0))})
	}))
	env := testkit.New(t, testkit.WithApp(ui))
	dom := env.HydrateSSR("/t")
	env.Flush()
	focusRow(root, "open rec-salary")
	env.Flush()
	id := dom.FocusedID()
	if id == "" || dom.QueryAll("#" + id)[0].Text() != "Paycheck (net)" {
		t.Fatalf("focused %q, want Paycheck (net)", id)
	}
}

func TestFocusRowMatchesQueryOpenKey(t *testing.T) {
	root := &h.ElRef{}
	mux := router.New()
	mux.Handle("/t", func(ctx context.Context, _ *router.Context) h.Node {
		return h.Div(h.Ref(root), Rows(ctx, RowsOpts{
			Label: kit.Lit("Accounts"),
			Rows: rx.Const([]Row{
				{ID: "acct-savings", Title: "Savings", Href: "?open=acct-savings"},
				{ID: "acct-checking", Title: "Checking", Href: "?open=acct-checking"},
			}),
		}))
	})
	ui := app.New(mux, app.WithSetup(func(ctx context.Context) context.Context {
		return Provide(ctx, &Runtime{Commits: rx.New(uint64(0))})
	}))
	env := testkit.New(t, testkit.WithApp(ui))
	dom := env.HydrateSSR("/t")
	env.Flush()
	for _, key := range []string{"open=acct-checking", "view=all&open=acct-checking"} {
		focusRow(root, key)
		env.Flush()
		id := dom.FocusedID()
		if id == "" || dom.QueryAll("#" + id)[0].Text() != "Checking" {
			t.Fatalf("focusRow(%q) focused %q, want Checking", key, id)
		}
	}
}

// TestNonDeferredRecordDrawerDoesNotStayOnInvisibleHolder pins R7B-6-2: when a non-deferred drawer
// (such as ?open=close or an async ?open=new picker) mounts a [data-record] or non-field body,
// focus must leave the invisible [data-drawer-hold] container for the drawer's Close button.
func TestNonDeferredRecordDrawerDoesNotStayOnInvisibleHolder(t *testing.T) {
	run := func(t *testing.T, key string, async bool) {
		t.Helper()
		openKey := rx.New("")
		release := make(chan struct{})
		started := rx.New(false)
		mux := router.New()
		mux.Layout(func(ctx context.Context, _ *router.Context, outlet h.Node) h.Node {
			return h.Div(
				h.If(started.Get, func(context.Context) h.Node { return outlet }),
				h.Div(h.ID("modal-root")),
			)
		}, func(mux *router.Mux) {
			mux.Handle("/t", func(ctx context.Context, _ *router.Context) h.Node {
				return h.Div(
					Drawer(ctx, DrawerOpts{
						Key:   openKey.Get,
						Close: func() { openKey.Set("") },
						Title: func(string) kit.Text { return kit.Lit("Close month") },
						Body: func(ctx context.Context, _ string, _ func()) h.Node {
							if !async {
								return h.Div(h.Data("record", ""), h.P(h.T("All set.")), h.Button(h.ID("act"), h.Type("button"), h.T("Move")))
							}
							data := Read(ctx, func(ctx context.Context) (string, error) {
								select {
								case <-release:
									return "done", nil
								case <-ctx.Done():
									return "", ctx.Err()
								}
							})
							return Load(ctx, LoadOpts[string]{
								Data:  data,
								Lines: 4,
								View: func(ctx context.Context, _ rx.Getter[string]) h.Node {
									return h.Div(h.Data("record", ""), h.P(h.T("Loaded.")))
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
		var inToast atomic.Bool
		wireTestFocus(t, dom, &inToast)
		started.Set(true)
		dom.Flush()

		openKey.Set(key)
		dom.Flush()
		holderEls := dom.QueryAll(`[data-drawer-hold]`)
		handles := dom.QueryAllHandles(`[data-drawer-hold]`)
		if len(holderEls) != 1 || len(handles) != 1 {
			t.Fatalf("expected [data-drawer-hold] for %q, got %d", key, len(holderEls))
		}
		holderID, _ := holderEls[0].Attr("id")
		if holderID == "" {
			t.Fatal("expected [data-drawer-hold] to have an id")
		}
		// Simulate FocusTrap landing on holder (focus + focus event as browsers dispatch).
		handles[0].Focus()
		holderEls[0].DispatchEventData("focus", testkit.EventData{})
		dom.Flush()
		if async {
			// While loading, focus stays on holder so early keys are buffered.
			if got := dom.FocusedID(); got != holderID {
				t.Fatalf("while loading, focused %q, want holder %q", got, holderID)
			}
			close(release)
		}
		deadline := time.Now().Add(2 * time.Second)
		for time.Now().Before(deadline) {
			dom.Flush()
			if dom.FocusedID() != holderID {
				return
			}
			time.Sleep(10 * time.Millisecond)
		}
		t.Fatalf("focus stayed stranded on invisible holder %q after opening %q (async=%v)", holderID, key, async)
	}

	t.Run("immediate record drawer", func(t *testing.T) { run(t, "open=close", false) })
	t.Run("async load resolving to record", func(t *testing.T) { run(t, "open=new", true) })
}
