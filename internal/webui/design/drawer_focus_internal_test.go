// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package design

import (
	"context"
	"testing"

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
